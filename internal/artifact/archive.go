package artifact

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/filetree"
)

func reserved(name string) bool {
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if part == ".git" {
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
		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			link, err = os.Readlink(file)
			if err != nil {
				return err
			}
			if err := filetree.ValidateLink(workspace, rel, link); err != nil {
				return err
			}
		}
		if !info.Mode().IsRegular() && !info.IsDir() && link == "" {
			return fmt.Errorf("unsupported checkpoint entry %s", rel)
		}
		header, err := tar.FileInfoHeader(info, link)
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
		if info.IsDir() || link != "" {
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
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := extractCheckpoint(ctx, r, stage); err != nil {
		return err
	}
	if err := clearSource(destination); err != nil {
		return err
	}
	return filetree.Copy(stage, destination)
}

func extractCheckpoint(ctx context.Context, r io.Reader, destination string) error {
	tr := tar.NewReader(contextReader{ctx, r})
	seen := map[string]bool{}
	links := map[string]string{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if name == "." || name == ".." || strings.HasPrefix(name, "../") || path.IsAbs(name) || strings.Contains(h.Name, "\\") || reserved(name) || seen[name] {
			return fmt.Errorf("unsafe archive path %q", h.Name)
		}
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if _, ok := links[parent]; ok {
				return fmt.Errorf("archive path traverses a link: %s", name)
			}
		}
		seen[name] = true
		target := filepath.Join(destination, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeSymlink:
			if err := filetree.ValidateLink(destination, name, h.Linkname); err != nil {
				return err
			}
			links[name] = h.Linkname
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
	for name, target := range links {
		for other := range seen {
			if strings.HasPrefix(other, name+"/") {
				return fmt.Errorf("archive path traverses a link: %s", other)
			}
		}
		file := filepath.Join(destination, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return err
		}
		if err := os.Symlink(target, file); err != nil {
			return err
		}
	}
	for name, target := range links {
		if err := filetree.ValidateLink(destination, name, target); err != nil {
			return err
		}
	}
	return nil
}

// Clear checkpoint-owned source entries while retaining Git metadata. Native
// session homes live outside the checkout; repository configuration is source.
func clearSource(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if reserved(entry.Name()) {
			continue
		}
		target := filepath.Join(root, entry.Name())
		if entry.IsDir() {
			if err := clearSource(target); err != nil {
				return err
			}
			if err := os.Remove(target); err != nil && !errors.Is(err, syscall.ENOTEMPTY) {
				return err
			}
		} else if err := os.Remove(target); err != nil {
			return err
		}
	}
	return nil
}
