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
