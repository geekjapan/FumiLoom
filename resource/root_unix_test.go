//go:build darwin || linux

package resource

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestRootRejectsFIFO(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.png"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := root.Open(t.Context(), "pipe.png"); !errors.Is(err, ErrPath) {
		t.Fatal(err)
	}
}
