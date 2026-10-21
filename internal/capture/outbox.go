// Package capture durably queues worker evidence until central ingestion commits it.
package capture

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/ember-workbench/briquettes/internal/history"
	"golang.org/x/sys/unix"
)

const (
	pendingDirectory           = "pending"
	quarantineDirectory        = "quarantine"
	lockFilename               = ".lock"
	recordTempPrefix           = ".record-"
	recordExtension            = ".json"
	positionWidth              = 20
	directoryPermissions       = 0700
	recordPermissions          = 0600
	recordDiskLimit      int64 = 8 << 20
)

var (
	ErrCapacity      = errors.New("history outbox capacity exceeded")
	errCorruptRecord = errors.New("corrupt history outbox record")
)

type queuedRecord struct {
	name   string
	size   int64
	digest [sha256.Size]byte
}

// Outbox owns its directory exclusively. Close releases ownership; pending files
// survive. Callers must stop the sender before closing the outbox.
type Outbox struct {
	mu             sync.Mutex
	directory      string
	capacity, used int64
	position       uint64
	lock           *os.File
	records        map[string]queuedRecord
}

func OpenOutbox(directory string, capacity int64) (_ *Outbox, resultErr error) {
	if capacity <= 0 {
		return nil, fmt.Errorf("outbox capacity must be positive")
	}
	if err := os.MkdirAll(directory, directoryPermissions); err != nil {
		return nil, fmt.Errorf("create outbox: %w", err)
	}
	lock, err := os.OpenFile(filepath.Join(directory, lockFilename), os.O_CREATE|os.O_RDWR, recordPermissions)
	if err != nil {
		return nil, fmt.Errorf("open outbox lock: %w", err)
	}
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, errors.Join(fmt.Errorf("lock outbox: %w", err), lock.Close())
	}
	box := &Outbox{directory: directory, capacity: capacity, lock: lock, records: make(map[string]queuedRecord)}
	defer func() {
		if resultErr != nil {
			resultErr = errors.Join(resultErr, box.Close())
		}
	}()
	for _, name := range []string{pendingDirectory, quarantineDirectory} {
		if err := os.MkdirAll(filepath.Join(directory, name), directoryPermissions); err != nil {
			return nil, err
		}
	}
	if err := box.recover(); err != nil {
		return nil, fmt.Errorf("recover outbox: %w", err)
	}
	return box, nil
}

func (b *Outbox) recover() error {
	for _, directory := range []string{pendingDirectory, quarantineDirectory} {
		entries, err := os.ReadDir(filepath.Join(b.directory, directory))
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			path := filepath.Join(b.directory, directory, name)
			if directory == pendingDirectory && strings.HasPrefix(name, recordTempPrefix) {
				if err := os.RemoveAll(path); err != nil {
					return err
				}
				continue
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() && !(info.IsDir() && strings.HasSuffix(name, bundleExtension)) {
				return fmt.Errorf("unexpected non-regular outbox entry %q", name)
			}
			entrySize, err := queuedSize(path)
			if err != nil {
				return err
			}
			b.used += entrySize
			if len(name) > positionWidth {
				if position, err := strconv.ParseUint(name[:positionWidth], 10, 64); err == nil && position > b.position {
					b.position = position
				}
			}
			if directory != pendingDirectory {
				continue
			}
			data, record, err := readRecord(path)
			if err == nil && info.IsDir() {
				err = verifyBundle(context.Background(), path, record)
			}
			if err != nil {
				if !errors.Is(err, errCorruptRecord) {
					return err
				}
				b.used -= entrySize // quarantine is counted in its own recovery pass.
				slog.Error("corrupt history record quarantined", "filename", name, "error", err)
				if err := os.Rename(path, filepath.Join(b.directory, quarantineDirectory, name)); err != nil {
					return err
				}
				continue
			}
			if _, exists := b.records[record.ID]; exists {
				return fmt.Errorf("duplicate queued identity %q", record.ID)
			}
			b.records[record.ID] = queuedRecord{name: name, size: entrySize, digest: sha256.Sum256(data)}
		}
	}
	return errors.Join(syncDirectory(filepath.Join(b.directory, pendingDirectory)), syncDirectory(filepath.Join(b.directory, quarantineDirectory)))
}

func readRecord(path string) ([]byte, history.Record, error) {
	if strings.HasSuffix(path, bundleExtension) {
		path = filepath.Join(path, bundleRecordFilename)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, history.Record{}, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, recordDiskLimit+1))
	err = errors.Join(readErr, file.Close())
	if err != nil {
		return nil, history.Record{}, err
	}
	if int64(len(data)) > recordDiskLimit {
		return nil, history.Record{}, fmt.Errorf("%w: %w", errCorruptRecord, history.ErrTooLarge)
	}
	var record history.Record
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, record, fmt.Errorf("%w: %w", errCorruptRecord, err)
	}
	if err := record.Validate(); err != nil {
		return nil, record, fmt.Errorf("%w: %w", errCorruptRecord, err)
	}
	return data, record, nil
}

func (b *Outbox) Append(ctx context.Context, record history.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := record.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if int64(len(data)) > recordDiskLimit {
		return history.ErrTooLarge
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return os.ErrClosed
	}
	digest := sha256.Sum256(data)
	if previous, exists := b.records[record.ID]; exists {
		if previous.digest != digest {
			return history.ErrConflict
		}
		return nil
	}
	if b.used+int64(len(data)) > b.capacity {
		return ErrCapacity
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b.position++
	name := fmt.Sprintf("%0*d-%s%s", positionWidth, b.position, record.ID, recordExtension)
	if err := writeAtomic(filepath.Join(b.directory, pendingDirectory), name, data); err != nil {
		return fmt.Errorf("persist outbox record: %w", err)
	}
	b.records[record.ID] = queuedRecord{name: name, size: int64(len(data)), digest: digest}
	b.used += int64(len(data))
	return nil
}

func (b *Outbox) Pending(ctx context.Context, maxRecords, maxBytes int) ([]history.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxRecords <= 0 || maxRecords > history.BatchRecordLimit || maxBytes <= 0 || int64(maxBytes) > history.BatchBodyLimit {
		return nil, history.ErrInvalid
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return nil, os.ErrClosed
	}
	queue := make([]queuedRecord, 0, len(b.records))
	for _, entry := range b.records {
		queue = append(queue, entry)
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i].name < queue[j].name })
	result := make([]history.Record, 0, min(len(queue), maxRecords))
	var size int64
	for _, entry := range queue {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		_, record, err := readRecord(filepath.Join(b.directory, pendingDirectory, entry.name))
		if err != nil {
			if errors.Is(err, errCorruptRecord) {
				var id string
				for key, value := range b.records {
					if value.name == entry.name {
						id = key
						break
					}
				}
				if moveErr := b.quarantine(id); moveErr != nil {
					return nil, errors.Join(err, moveErr)
				}
				slog.ErrorContext(ctx, "corrupt history record quarantined", "record_id", id, "error", err)
				continue
			}
			return nil, err
		}
		cost, err := record.TransportSize()
		if err != nil {
			return nil, err
		}
		if size+cost > int64(maxBytes) {
			break
		}
		result = append(result, record)
		size += cost
		if len(result) == maxRecords {
			break
		}
	}
	return result, nil
}

func (b *Outbox) Ack(ctx context.Context, ids []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return os.ErrClosed
	}
	for _, id := range ids {
		entry, ok := b.records[id]
		if !ok {
			continue
		}
		path := filepath.Join(b.directory, pendingDirectory, entry.name)
		// Rename first: a crash during recursive removal must never recover a
		// partly deleted acknowledged bundle as a pending source record.
		removed := filepath.Join(b.directory, pendingDirectory, recordTempPrefix+entry.name)
		if err := os.Rename(path, removed); err != nil {
			return err
		}
		if err := syncDirectory(filepath.Dir(path)); err != nil {
			return err
		}
		if err := os.RemoveAll(removed); err != nil {
			return err
		}
		delete(b.records, id)
		b.used -= entry.size
	}
	return syncDirectory(filepath.Join(b.directory, pendingDirectory))
}

func (b *Outbox) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return nil
	}
	err := b.lock.Close()
	b.lock = nil
	return err
}

// Quarantine retains a rejected original for inspection without blocking later
// records. Its bytes continue to count against the outbox capacity.
func (b *Outbox) Quarantine(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return os.ErrClosed
	}
	return b.quarantine(id)
}

// quarantine requires the outbox mutex.
func (b *Outbox) quarantine(id string) error {
	entry, ok := b.records[id]
	if !ok {
		return nil
	}
	if err := os.Rename(filepath.Join(b.directory, pendingDirectory, entry.name), filepath.Join(b.directory, quarantineDirectory, entry.name)); err != nil {
		return err
	}
	delete(b.records, id)
	return errors.Join(syncDirectory(filepath.Join(b.directory, pendingDirectory)), syncDirectory(filepath.Join(b.directory, quarantineDirectory)))
}

func writeAtomic(directory, name string, data []byte) (resultErr error) {
	file, err := os.CreateTemp(directory, recordTempPrefix)
	if err != nil {
		return err
	}
	path := file.Name()
	defer func() {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	_, writeErr := file.Write(data)
	resultErr = errors.Join(writeErr, file.Sync(), file.Close())
	if resultErr != nil {
		return resultErr
	}
	if err := os.Rename(path, filepath.Join(directory, name)); err != nil {
		return err
	}
	return syncDirectory(directory)
}

func syncDirectory(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}
