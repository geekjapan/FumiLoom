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
	assets := filepath.Join(dir, "assets")
	if err := os.Mkdir(assets, 0700); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(assets, "signal.png")
	png, err := os.ReadFile("../../testdata/m2/assets/signal.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(image, png, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("![信号](signal.png)"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"convert", source, "--from", "markdown", "--to", "html", "-o", path, "--force", "--resource-root", assets, "--diagnostics-format", "json"}
	if code := run(t.Context(), args, io.Discard, io.Discard); code != 0 {
		t.Fatalf("warm-up exit %d", code)
	}
	initial, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Hold scheduling width constant so new GC workers do not obscure file ownership.
	oldProcs := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(oldProcs)
	type reading struct{ handles, goroutines, threads int }
	read := func() reading {
		threads, _ := runtime.ThreadCreateProfile(nil)
		return reading{handleCount(t), runtime.NumGoroutine(), threads}
	}
	cold := read()
	runtime.GC()
	window := func() reading {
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
		if err != nil || len(items) != 3 {
			t.Fatalf("leftover temporary files: %v %v", items, err)
		}
		assertFixturesClosed(t, dir, assets, source, image, path)
		return read()
	}
	warm := window()
	first := window()
	second := window()
	t.Logf("process samples (handles, goroutines, runtime threads) cold=%v warm=%v first=%v second=%v; source, PNG, HTML and both directories closed after each window", cold, warm, first, second)
	for _, got := range []reading{first, second} {
		if got.handles > warm.handles+2 || got.goroutines > warm.goroutines+1 {
			t.Fatalf("lifecycle grew from %v to %v", warm, got)
		}
	}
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
