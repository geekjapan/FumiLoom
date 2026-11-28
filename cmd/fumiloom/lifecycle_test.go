//go:build linux || darwin || windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

func TestDeadlineAndRepeatedConversionsReleaseHandles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.html")
	source := filepath.Join(dir, "source.md")
	if err := os.WriteFile(source, []byte("![信号](assets/signal.png)"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"convert", source, "--from", "markdown", "--to", "html", "-o", path, "--force", "--resource-root", "../../testdata/m2", "--diagnostics-format", "json"}
	if code := run(t.Context(), args, io.Discard, io.Discard); code != 0 {
		t.Fatalf("warm-up exit %d", code)
	}
	initial, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fd := handleCount(t)
	before := runtime.NumGoroutine()
	var diag bytes.Buffer
	for range 64 {
		if code := run(t.Context(), args, io.Discard, io.Discard); code != 0 {
			t.Fatalf("normal exit %d", code)
		}
		diag.Reset()
		expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		code := run(expired, args, io.Discard, &diag)
		cancel()
		if code != 1 {
			t.Fatalf("deadline exit %d %s", code, diag.String())
		}
		var msg struct{ Code string }
		if err := json.Unmarshal(diag.Bytes(), &msg); err != nil || msg.Code != "conversion-timeout" {
			t.Fatalf("deadline diagnostic %s %v", diag.Bytes(), err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, initial) {
		t.Fatal("previous output damaged", err)
	}
	items, err := os.ReadDir(dir)
	if err != nil || len(items) != 2 {
		t.Fatalf("leftover temporary files: %v %v", items, err)
	}
	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > before+1 && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	afterFD, after := handleCount(t), runtime.NumGoroutine()
	if afterFD > fd+2 || after > before+1 {
		t.Fatalf("handles %d -> %d; goroutines %d -> %d", fd, afterFD, before, after)
	}
	t.Logf("64 success + 64 expired: handles %d -> %d; goroutines %d -> %d", fd, afterFD, before, after)
}

type slowInspectOutput struct{}

func (slowInspectOutput) Write(p []byte) (int, error) {
	time.Sleep(2 * time.Second)
	return len(p), nil
}

func TestInspectFlagDeadlineDuringWrite(t *testing.T) {
	source := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(source, []byte("book"), 0600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		var diag bytes.Buffer
		args := []string{"inspect", source, "--from", "plaintext", "--timeout", "1s", "--diagnostics-format", "json"}
		if got := run(t.Context(), args, slowInspectOutput{}, &diag); got != 1 {
			t.Fatalf("exit %d", got)
		}
		var msg struct{ Code string }
		if err := json.Unmarshal(diag.Bytes(), &msg); err != nil || msg.Code != "conversion-timeout" {
			t.Fatalf("unexpected diagnostic %q", diag.String())
		}
	})
}
