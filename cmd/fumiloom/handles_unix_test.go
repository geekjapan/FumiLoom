//go:build linux || darwin

package main

import (
	"os"
	"testing"
)

func handleCount(t *testing.T) int {
	t.Helper()
	fds, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(fds)
}
