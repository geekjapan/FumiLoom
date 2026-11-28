//go:build linux || darwin || windows

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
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
		if code := run(t.Context(), append(args, "--timeout", "1ns"), io.Discard, &diag); code != 1 {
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
