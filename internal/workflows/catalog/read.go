package catalog

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

// Mounted ConfigMaps commonly project files through ..data symlinks. Follow
// those within the supplied root, without accepting references outside it.
func readWithin(root, name string) ([]byte, error) {
	if filepath.IsAbs(name) {
		return nil, fmt.Errorf("configuration path must be relative to its root")
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	physical, err = filepath.Abs(physical)
	if err != nil {
		return nil, err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return nil, err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(physical, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("configuration path escapes its root")
	}
	data, err := readConfig(target)
	if err == nil && len(data) > definition.MaxFileSize {
		return nil, fmt.Errorf("configuration exceeds %d bytes", definition.MaxFileSize)
	}
	return data, err
}

func readConfig(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func(close func() error) { _ = close() }(f.Close) // Best-effort cleanup.
	return io.ReadAll(io.LimitReader(f, definition.MaxFileSize+1))
}
