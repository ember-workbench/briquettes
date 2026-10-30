package codevisit

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxCheckoutLinkTraversals = 40

// copyCheckoutTree preserves regular files and safe link entries, never reading through a
// link. The destination must be exclusively owned by the caller.
func copyCheckoutTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, rel)
		if entry.IsDir() {
			if info, err := os.Lstat(target); err == nil && !info.IsDir() {
				if err := os.Remove(target); err != nil {
					return err
				}
			}
			return os.MkdirAll(target, 0755)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := validateCheckoutLink(source, rel, link); err != nil {
				return err
			}
			if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
				return err
			}
			return os.Symlink(link, target)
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
		// Remove existing entries before writing; a prior partial copy may contain
		// a link, and opening it would follow that link.
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}

// validateCheckoutLink allows relative and dangling links contained in root. Resolve
// existing link components explicitly, including '..' after a link component.
func validateCheckoutLink(root, name, target string) error {
	if target == "" || filepath.IsAbs(target) || strings.Contains(target, "\\") {
		return fmt.Errorf("unsafe symlink %s -> %s", name, target)
	}
	pending := strings.Split(filepath.ToSlash(filepath.Dir(name))+"/"+target, "/")
	var stack []string
	links := 0
	for len(pending) > 0 {
		part := pending[0]
		pending = pending[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if len(stack) == 0 {
				return fmt.Errorf("symlink escapes tree: %s", name)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		stack = append(stack, part)
		path := filepath.Join(append([]string{root}, stack...)...)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		links++
		if links > maxCheckoutLinkTraversals {
			return fmt.Errorf("symlink cycle: %s", name)
		}
		next, err := os.Readlink(path)
		if err != nil {
			return err
		}
		if filepath.IsAbs(next) || strings.Contains(next, "\\") {
			return fmt.Errorf("symlink escapes tree: %s", name)
		}
		stack = stack[:len(stack)-1]
		pending = append(strings.Split(filepath.ToSlash(next), "/"), pending...)
	}
	return nil
}
