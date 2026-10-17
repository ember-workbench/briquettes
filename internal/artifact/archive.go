package artifact

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"example.com/software-factory/internal/contracts"
)

func reserved(name string) bool {
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if part == ".git" || part == ".codex" || part == ".claude" {
			return true
		}
	}
	return false
}

func (s *Store) Snapshot(ctx context.Context, jobID, workspace string) (contracts.ArtifactRef, error) {
	var ref contracts.ArtifactRef
	f, err := os.CreateTemp(s.root, ".snapshot-*")
	if err != nil {
		return ref, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	tw := tar.NewWriter(f)
	err = filepath.WalkDir(workspace, func(file string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(workspace, file)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if reserved(rel) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return fmt.Errorf("unsupported checkpoint entry %s", rel)
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Uid = 0
		header.Gid = 0
		header.Uname = ""
		header.Gname = ""
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		source, err := os.Open(file)
		if err != nil {
			return err
		}
		defer source.Close()
		_, err = io.Copy(tw, contextReader{ctx, source})
		return err
	})
	closeErr := tw.Close()
	if err != nil {
		return ref, err
	}
	if closeErr != nil {
		return ref, closeErr
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return ref, err
	}
	return s.Put(ctx, jobID, "application/x-tar", f)
}

// Restore is intended for an exclusively owned checkout. It replaces source
// files while retaining its private Git metadata, which checkpoints never carry.
func (s *Store) Restore(ctx context.Context, jobID string, ref contracts.ArtifactRef, destination string) error {
	if ref.MediaType != "application/x-tar" {
		return fmt.Errorf("expected file checkpoint")
	}
	r, err := s.Open(ctx, jobID, ref)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := os.MkdirAll(destination, 0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(destination)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == ".git" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(destination, entry.Name())); err != nil {
			return err
		}
	}
	tr := tar.NewReader(contextReader{ctx, r})
	seen := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if name == "." || name == ".." || strings.HasPrefix(name, "../") || path.IsAbs(name) || strings.Contains(h.Name, "\\") || reserved(name) || seen[name] {
			return fmt.Errorf("unsafe archive path %q", h.Name)
		}
		seen[name] = true
		target := filepath.Join(destination, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if h.Size < 0 || h.Size > 1024*1024*1024 {
				return fmt.Errorf("checkpoint member too large")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, os.FileMode(h.Mode)&0777)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(f, tr)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return fmt.Errorf("unsupported archive entry type %d", h.Typeflag)
		}
	}
}
