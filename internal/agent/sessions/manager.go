package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	manifestSuffix       = ".conversation.json"
	nativeHomeDirectory  = "native-home"
	stateTempPattern     = ".state-*"
	stateSizeLimit       = 16 * 1024
	privateDirectoryMode = 0700
	privateFileMode      = 0600
)

// Conversation holds identity under an already-owned workspace lease.
type Conversation struct {
	dir      string
	manifest manifest
}

// Open retains an exact conversation and rejects missing established state.
// Identity is a digest of the frozen runtime and response schema, never secrets.
// Initialization is permitted only on the first configured step visit. The
// manifest lives beside the directory so deleting native state cannot erase it.
func Open(ctx context.Context, dir, identity string, initialize bool) (*Conversation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(identity) == "" {
		return nil, fmt.Errorf("conversation identity is required")
	}
	conversation := &Conversation{dir: dir}
	err := readJSON(ctx, dir+manifestSuffix, &conversation.manifest)
	if errors.Is(err, os.ErrNotExist) {
		if !initialize {
			return nil, fmt.Errorf("established conversation identity is unavailable")
		}
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if len(entries) != 0 {
			return nil, fmt.Errorf("established conversation identity is unavailable")
		}
		if err := os.MkdirAll(conversation.Home(), privateDirectoryMode); err != nil {
			return nil, err
		}
		conversation.manifest.Identity = identity
		if err := conversation.save(ctx); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if conversation.manifest.Identity != identity {
		return nil, fmt.Errorf("conversation runtime or schema identity changed")
	}
	info, err := os.Lstat(conversation.Home())
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("established conversation home is unavailable")
	}
	if conversation.manifest.NativeID != "" {
		if err := ValidateNativeID(conversation.manifest.NativeID); err != nil {
			return nil, err
		}
	}
	return conversation, nil
}

func (c *Conversation) Home() string {
	return filepath.Join(c.dir, nativeHomeDirectory)
}

func (c *Conversation) NativeID() string { return c.manifest.NativeID }

// RecordNativeID persists identity when the CLI first emits it.
func (c *Conversation) RecordNativeID(ctx context.Context, id string) error {
	if err := ValidateNativeID(id); err != nil {
		return err
	}
	if c.manifest.NativeID != "" && c.manifest.NativeID != id {
		return fmt.Errorf("native conversation identity changed")
	}
	if c.manifest.NativeID == id {
		return nil
	}
	previous := c.manifest
	c.manifest.NativeID = id
	if err := c.save(ctx); err != nil {
		c.manifest = previous
		return err
	}
	return nil
}

func (c *Conversation) save(ctx context.Context) error {
	return writeJSON(ctx, c.dir+manifestSuffix, c.manifest)
}

func readJSON(ctx context.Context, path string, target any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(file.Close) // Best-effort cleanup.
	data, err := io.ReadAll(io.LimitReader(file, stateSizeLimit+1))
	if err != nil {
		return err
	}
	if len(data) > stateSizeLimit {
		return fmt.Errorf("conversation state exceeds size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("conversation state must contain exactly one JSON value")
	}
	return nil
}

func writeJSON(ctx context.Context, path string, value any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > stateSizeLimit {
		return fmt.Errorf("conversation state exceeds size limit")
	}
	file, err := os.CreateTemp(filepath.Dir(path), stateTempPattern)
	if err != nil {
		return err
	}
	defer func(path string) { _ = os.Remove(path) }(file.Name()) // Best-effort temporary-file cleanup.
	defer func(close func() error) { _ = close() }(file.Close)   // Best-effort cleanup.
	if err := file.Chmod(privateFileMode); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
