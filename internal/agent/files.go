package agent

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"example.com/software-factory/internal/process"
)

func git(ctx context.Context, repo string, args ...string) (string, error) {
	var out bytes.Buffer
	argv := append([]string{"git", "-c", "user.name=Factory", "-c", "user.email=factory@localhost"}, args...)
	if err := process.Run(ctx, process.Command{Name: argv[0], Args: argv[1:], Dir: repo, Output: &out}); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, out.String())
	}
	return strings.TrimSpace(out.String()), nil
}

// copyTree rejects symlinks so one job cannot redirect the worker outside its workspace.
func copyTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, rel)
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlinks are unsupported: %s", rel)
		}
		if entry.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported file: %s", rel)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
