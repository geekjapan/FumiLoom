package main

import (
	"syscall"
	"testing"
	"unsafe"
)

var getProcessHandleCount = syscall.NewLazyDLL("kernel32.dll").NewProc("GetProcessHandleCount")

func handleCount(t *testing.T) int {
	t.Helper()
	var count uint32
	proc, err := syscall.GetCurrentProcess()
	if err != nil {
		t.Fatal(err)
	}
	ok, _, err := getProcessHandleCount.Call(uintptr(proc), uintptr(unsafe.Pointer(&count)))
	if ok == 0 {
		t.Fatal(err)
	}
	return int(count)
}

// A share mode of zero excludes concurrent opens for reading, writing and deletion.
func assertFixturesClosed(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		name, err := syscall.UTF16PtrFromString(path)
		if err != nil {
			t.Fatal(err)
		}
		h, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			t.Fatalf("exclusive fixture open failed for %s: %v", path, err)
		}
		if err := syscall.CloseHandle(h); err != nil {
			t.Fatal(err)
		}
	}
}
