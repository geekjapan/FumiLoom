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

func assertFixturesClosed(t *testing.T, paths ...string) {
	t.Helper()
	fds, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		fixture, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, fd := range fds {
			info, err := os.Stat("/dev/fd/" + fd.Name())
			if err == nil && os.SameFile(fixture, info) {
				t.Fatalf("fixture %s remains open on fd %s", path, fd.Name())
			}
		}
	}
}
