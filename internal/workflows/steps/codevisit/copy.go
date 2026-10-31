package codevisit

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxCheckoutLinkTraversals = 40

// validateCheckoutTree rejects unsafe entries before a checkout is published.
func validateCheckoutTree(root string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return validateCheckoutLink(root, rel, link)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported file: %s", rel)
		}
		return nil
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
