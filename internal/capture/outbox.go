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

	"golang.org/x/sys/unix"

	"github.com/ember-workbench/briquettes/internal/events"
)

const (
	pendingDirectory             = "pending"
	quarantineDirectory          = "quarantine"
	lockFilename                 = ".lock"
	recordTempPrefix             = ".record-"
	acknowledgedTempPrefix       = ".acked-"
	recordExtension              = ".json"
	positionWidth                = 20
	directoryPermissions         = 0700
	recordPermissions            = 0600
	recordDiskLimit        int64 = 8 << 20
)

var (
	// ErrCapacity reports that retaining an original would exceed the private outbox quota.
	ErrCapacity      = errors.New("history outbox capacity exceeded")
	errCorruptRecord = errors.New("corrupt history outbox record")
)

type queuedRecord struct {
	name      string
	directory string
	size      int64
	digest    [sha256.Size]byte
}

// Outbox owns its directory exclusively. Close releases ownership; pending files
// survive. Callers must stop the sender before closing the outbox.
type Outbox struct {
	mu                   sync.Mutex
	directory            string
	executionRoot, group string
	capacity, used       int64
	position             uint64
	lock                 *os.File
	records              map[string]queuedRecord
	garbage              map[string]int64
}

// OpenOutbox opens and recovers a private durable outbox under an exclusive process lock.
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
	box := &Outbox{directory: directory, capacity: capacity, lock: lock, records: make(map[string]queuedRecord), garbage: make(map[string]int64)}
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

func (b *Outbox) recover() error { return b.recoverDirectory(b.directory) }

func (b *Outbox) recoverDirectory(location string) error {
	for _, directory := range []string{pendingDirectory, quarantineDirectory} {
		entries, err := os.ReadDir(filepath.Join(location, directory))
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			path := filepath.Join(location, directory, name)
			if directory == pendingDirectory && (strings.HasPrefix(name, recordTempPrefix) || strings.HasPrefix(name, acknowledgedTempPrefix)) {
				if err := os.RemoveAll(path); err != nil {
					size, sizeErr := queuedSize(path)
					if sizeErr != nil {
						return errors.Join(err, sizeErr)
					}
					b.garbage[path] = size
					b.used += size
					slog.Warn("acknowledged outbox cleanup deferred", "filename", name, "error", err)
				}
				continue
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() && (!info.IsDir() || !strings.HasSuffix(name, bundleExtension)) {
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
				if err := os.Rename(path, filepath.Join(location, quarantineDirectory, name)); err != nil {
					return err
				}
				continue
			}
			if _, exists := b.records[record.ID]; exists {
				return fmt.Errorf("duplicate queued identity %q", record.ID)
			}
			b.records[record.ID] = queuedRecord{directory: location, name: name, size: entrySize, digest: sha256.Sum256(data)}
		}
	}
	return errors.Join(syncDirectory(filepath.Join(location, pendingDirectory)), syncDirectory(filepath.Join(location, quarantineDirectory)))
}

func readRecord(path string) ([]byte, events.Record, error) {
	bundle := strings.HasSuffix(path, bundleExtension)
	if bundle {
		path = filepath.Join(path, bundleRecordFilename)
	}
	file, err := os.Open(path)
	if err != nil {
		if bundle && errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("%w: missing bundle manifest: %w", errCorruptRecord, err)
		}
		return nil, events.Record{}, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, recordDiskLimit+1))
	err = errors.Join(readErr, file.Close())
	if err != nil {
		return nil, events.Record{}, err
	}
	if int64(len(data)) > recordDiskLimit {
		return nil, events.Record{}, fmt.Errorf("%w: %w", errCorruptRecord, events.ErrTooLarge)
	}
	var record events.Record
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, record, fmt.Errorf("%w: %w", errCorruptRecord, err)
	}
	if err := record.Validate(); err != nil {
		return nil, record, fmt.Errorf("%w: %w", errCorruptRecord, err)
	}
	return data, record, nil
}

// Append durably stores one original, rejecting conflicts and enforcing the byte quota.
func (b *Outbox) Append(ctx context.Context, record events.Record) error {
	state, err := b.readState(ctx)
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(state.Close) // Best-effort cleanup.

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
		return events.ErrTooLarge
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return os.ErrClosed
	}
	digest := sha256.Sum256(data)
	location, err := b.recordDirectory(record.ExecutionID)
	if err != nil {
		return err
	}
	b.retryCleanup(ctx)
	if previous, exists := b.records[record.ID]; exists {
		if previous.digest != digest {
			return events.ErrConflict
		}
		return syncDirectory(filepath.Join(location, pendingDirectory))
	}
	if b.used+int64(len(data)) > b.capacity {
		return ErrCapacity
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b.position++
	name := fmt.Sprintf("%0*d-%s%s", positionWidth, b.position, record.ID, recordExtension)
	published, err := publishAtomic(filepath.Join(location, pendingDirectory), name, data)
	if published {
		b.records[record.ID] = queuedRecord{directory: location, name: name, size: int64(len(data)), digest: digest}
		b.used += int64(len(data))
	}
	if err != nil {
		return fmt.Errorf("persist outbox record: %w", err)
	}
	return nil
}

// Pending reads a bounded delivery batch while retaining corrupt originals in quarantine.
func (b *Outbox) Pending(ctx context.Context, maxRecords, maxBytes int) ([]events.Record, error) {
	state, err := b.readState(ctx)
	if err != nil {
		return nil, err
	}
	defer func(close func() error) { _ = close() }(state.Close) // Best-effort cleanup.

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxRecords <= 0 || maxRecords > events.BatchRecordLimit || maxBytes <= 0 || int64(maxBytes) > events.BatchBodyLimit {
		return nil, events.ErrInvalid
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return nil, os.ErrClosed
	}
	b.retryCleanup(ctx)
	queue := make([]queuedRecord, 0, len(b.records))
	for _, entry := range b.records {
		queue = append(queue, entry)
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i].name < queue[j].name })
	result := make([]events.Record, 0, min(len(queue), maxRecords))
	var size int64
	for _, entry := range queue {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := filepath.Join(entry.directory, pendingDirectory, entry.name)
		_, record, err := readRecord(path)
		if err == nil && strings.HasSuffix(entry.name, bundleExtension) {
			err = verifyBundle(ctx, path, record)
		}
		if err != nil {
			if errors.Is(err, errCorruptRecord) {
				var id string
				for key, value := range b.records {
					if value.name == entry.name {
						id = key
						break
					}
				}
				if actual, sizeErr := queuedSize(path); sizeErr == nil {
					b.used += actual - entry.size
					entry.size = actual
					b.records[id] = entry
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

// Ack removes only records whose exact identities have been acknowledged.
func (b *Outbox) Ack(ctx context.Context, ids []string) error {
	state, err := b.readState(ctx)
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(state.Close) // Best-effort cleanup.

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
		path := filepath.Join(entry.directory, pendingDirectory, entry.name)
		// Rename first: a crash during recursive removal must never recover a
		// partly deleted acknowledged bundle as a pending source record.
		removedName := acknowledgedTempPrefix + entry.name
		removed := filepath.Join(entry.directory, pendingDirectory, removedName)
		if err := os.Rename(path, removed); err != nil {
			return err
		}
		// Once renamed the record is no longer pending, regardless of whether
		// cleanup or directory sync succeeds. Retain its charge until cleanup.
		delete(b.records, id)
		b.garbage[removed] = entry.size
		if err := syncDirectory(filepath.Dir(path)); err != nil {
			return err
		}
	}
	return b.cleanupGarbage()
}

// Close releases the outbox lock after callers have stopped appending and delivering.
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
	state, err := b.readState(ctx)
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(state.Close) // Best-effort cleanup.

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
	if err := os.Rename(filepath.Join(entry.directory, pendingDirectory, entry.name), filepath.Join(entry.directory, quarantineDirectory, entry.name)); err != nil {
		return err
	}
	delete(b.records, id)
	return errors.Join(syncDirectory(filepath.Join(entry.directory, pendingDirectory)), syncDirectory(filepath.Join(entry.directory, quarantineDirectory)))
}

// publishAtomic reports a successful rename separately from durability errors,
// so callers never lose live accounting for an already published entry.
func publishAtomic(directory, name string, data []byte) (published bool, resultErr error) {
	file, err := os.CreateTemp(directory, recordTempPrefix)
	if err != nil {
		return false, err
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
		return false, resultErr
	}
	if err := os.Rename(path, filepath.Join(directory, name)); err != nil {
		return false, err
	}
	return true, syncDirectory(directory)
}
func writeAtomic(directory, name string, data []byte) error {
	_, err := publishAtomic(directory, name, data)
	return err
}

// cleanupGarbage requires the mutex. Failure retains both attribution and quota;
// a later queue operation or restart retries cleanup without blocking delivery.
func (b *Outbox) cleanupGarbage() error {
	var result error
	for name, size := range b.garbage {
		if err := os.RemoveAll(name); err != nil {
			result = errors.Join(result, err)
			continue
		}
		if err := syncDirectory(filepath.Dir(name)); err != nil {
			result = errors.Join(result, err)
			continue
		}
		delete(b.garbage, name)
		b.used -= size
	}
	return result
}
func (b *Outbox) retryCleanup(ctx context.Context) {
	if err := b.cleanupGarbage(); err != nil {
		slog.WarnContext(ctx, "acknowledged outbox cleanup deferred", "error", err)
	}
}

func syncDirectory(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}
