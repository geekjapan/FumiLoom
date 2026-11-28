//go:build darwin || linux

package fileio

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestRegularInputDescriptorIsNonblocking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manuscript")
	if err := os.WriteFile(path, []byte("海"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := OpenRegular(t.Context(), nil, path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw, err := f.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var flags uintptr
	var errno syscall.Errno
	err = raw.Control(func(fd uintptr) { flags, _, errno = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFL, 0) })
	if err != nil || errno != 0 || flags&syscall.O_NONBLOCK == 0 {
		t.Fatalf("read flags %x, errno %v, control %v", flags, errno, err)
	}
}
