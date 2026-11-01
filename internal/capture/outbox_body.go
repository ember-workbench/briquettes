package capture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/events"
)

const (
	bundleExtension      = ".bundle"
	bundleRecordFilename = "record.json"
	bundleBodyFilename   = "body.data"
)

// AppendContent publishes a complete private entry. Holding the queue mutex while
// staging reserves all available bytes against concurrent appends and recovery.
func (b *Outbox) AppendContent(ctx context.Context, record events.Record, media string, source io.Reader, size int64) error {
	state, err := b.readState(ctx)
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(state.Close) // Best-effort cleanup.

	if err := ctx.Err(); err != nil {
		return err
	}
	if size < 0 || record.Body.Inline != nil || record.Body.Artifact != nil {
		return events.ErrInvalid
	}
	if size > artifact.UploadBodyLimit {
		return fmt.Errorf("%w: content exceeds upload bound", events.ErrTooLarge)
	}
	if size <= events.InlineBodyLimit {
		data, err := io.ReadAll(io.LimitReader(bodyContextReader{ctx, source}, size+1))
		if err != nil {
			return err
		}
		if int64(len(data)) != size {
			return fmt.Errorf("capture body size mismatch")
		}
		record.Body = events.InlineBody(data)
		return b.Append(ctx, record)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return os.ErrClosed
	}
	b.retryCleanup(ctx)
	if b.used+size > b.capacity {
		return ErrCapacity
	}
	location, err := b.recordDirectory(record.ExecutionID)
	if err != nil {
		return err
	}
	pending := filepath.Join(location, pendingDirectory)
	staging, err := os.MkdirTemp(pending, recordTempPrefix)
	if err != nil {
		return err
	}
	defer func(path string) { _ = os.RemoveAll(path) }(staging) // Best-effort temporary-file cleanup.
	f, err := os.OpenFile(filepath.Join(staging, bundleBodyFilename), os.O_CREATE|os.O_EXCL|os.O_WRONLY, recordPermissions)
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(bodyContextReader{ctx, source}, size+1))
	err = errors.Join(copyErr, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("capture body size mismatch")
	}
	ref, err := artifact.NewReference(media, hex.EncodeToString(hash.Sum(nil)))
	if err != nil {
		return err
	}
	record.Body = events.Body{Artifact: &ref, Size: size}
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
	digest := sha256.Sum256(data)
	if prior, ok := b.records[record.ID]; ok {
		if prior.digest != digest {
			return events.ErrConflict
		}
		return syncDirectory(pending)
	}
	cost := size + int64(len(data))
	if b.used+cost > b.capacity {
		return ErrCapacity
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := writeAtomic(staging, bundleRecordFilename, data); err != nil {
		return err
	}
	if err := syncDirectory(staging); err != nil {
		return err
	}
	b.position++
	name := fmt.Sprintf("%0*d-%s%s", positionWidth, b.position, record.ID, bundleExtension)
	if err := os.Rename(staging, filepath.Join(pending, name)); err != nil {
		return err
	}
	// Track a published rename even if directory fsync fails; a retry must not
	// publish a second entry with the same identity in this process.
	b.records[record.ID] = queuedRecord{directory: location, name: name, size: cost, digest: digest}
	b.used += cost
	return syncDirectory(pending)
}

// OpenBody opens an outbox record body for streaming; the caller must close it.
func (b *Outbox) OpenBody(ctx context.Context, id string) (io.ReadCloser, bool, error) {
	state, err := b.readState(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func(close func() error) { _ = close() }(state.Close) // Best-effort cleanup.

	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return nil, false, os.ErrClosed
	}
	entry, ok := b.records[id]
	if !ok {
		return nil, false, events.ErrNotFound
	}
	if !strings.HasSuffix(entry.name, bundleExtension) {
		return nil, false, nil
	}
	path := filepath.Join(entry.directory, pendingDirectory, entry.name)
	_, record, err := readRecord(path)
	if err != nil {
		return nil, true, err
	}
	if err := verifyBundle(ctx, path, record); err != nil {
		return nil, true, err
	}
	f, err := os.Open(filepath.Join(path, bundleBodyFilename))
	if err != nil {
		return nil, true, err
	}
	return &bodyContextCloser{bodyContextReader{ctx, f}, f}, true, nil
}
func verifyBundle(ctx context.Context, path string, record events.Record) error {
	if record.Body.Artifact == nil {
		return fmt.Errorf("%w: bundle has no content reference", errCorruptRecord)
	}
	f, err := os.Open(filepath.Join(path, bundleBodyFilename))
	if err != nil {
		return fmt.Errorf("%w: missing staged body: %w", errCorruptRecord, err)
	}
	hash := sha256.New()
	n, copyErr := io.Copy(hash, io.LimitReader(bodyContextReader{ctx, f}, artifact.UploadBodyLimit+1))
	err = errors.Join(copyErr, f.Close())
	if err != nil {
		return err
	}
	expected, err := artifact.NewReference(record.Body.Artifact.MediaType, hex.EncodeToString(hash.Sum(nil)))
	if err != nil || expected != *record.Body.Artifact || n != record.Body.Size {
		return fmt.Errorf("%w: staged content mismatch", errCorruptRecord)
	}
	return nil
}
func queuedSize(path string) (int64, error) {
	var total int64
	err := filepath.WalkDir(path, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected outbox entry %q", path)
		}
		total += info.Size()
		return nil
	})
	return total, err
}

type bodyContextReader struct {
	ctx    context.Context
	source io.Reader
}

// Read reads retained body bytes through the underlying reader.
func (r bodyContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(p)
}

type bodyContextCloser struct {
	bodyContextReader
	io.Closer
}
