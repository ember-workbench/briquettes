package artifact

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRestoreLinksWithoutFollowingOrEscaping(t *testing.T) {
	for _, target := range []string{"code.txt", "missing.txt", "../outside", "/tmp/outside"} {
		t.Run(target, func(t *testing.T) {
			var data bytes.Buffer
			tw := tar.NewWriter(&data)
			// A link before a file must not redirect extraction through that link.
			if err := tw.WriteHeader(&tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: target, Mode: 0777}); err != nil {
				t.Fatal(err)
			}
			tw.WriteHeader(&tar.Header{Name: "code.txt", Typeflag: tar.TypeReg, Size: 4, Mode: 0600})
			tw.Write([]byte("code"))
			tw.Close()
			store, _ := New(t.TempDir())
			ref, err := store.Put(context.Background(), "job", "application/x-tar", &data)
			if err != nil {
				t.Fatal(err)
			}
			dest := t.TempDir()
			os.WriteFile(filepath.Join(dest, "existing"), []byte("preserve on invalid input"), 0600)
			err = store.Restore(context.Background(), "job", ref, dest)
			if target == "code.txt" || target == "missing.txt" {
				if err != nil {
					t.Fatal(err)
				}
				if got, err := os.Readlink(filepath.Join(dest, "link")); err != nil || got != target {
					t.Fatal(got, err)
				}
			} else {
				if err == nil {
					t.Fatal("escaping link accepted")
				}
				if _, err := os.Stat(filepath.Join(dest, "existing")); err != nil {
					t.Fatal("invalid archive destroyed existing files", err)
				}
			}
		})
	}
}
func TestRestoreRejectsFileBelowLink(t *testing.T) {
	var data bytes.Buffer
	tw := tar.NewWriter(&data)
	tw.WriteHeader(&tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "directory", Mode: 0777})
	tw.WriteHeader(&tar.Header{Name: "link/file", Typeflag: tar.TypeReg, Size: 1, Mode: 0600})
	tw.Write([]byte("x"))
	tw.Close()
	store, _ := New(t.TempDir())
	ref, err := store.Put(context.Background(), "job", "application/x-tar", &data)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Restore(context.Background(), "job", ref, t.TempDir()); err == nil {
		t.Fatal("archive extraction followed a link entry")
	}
}
