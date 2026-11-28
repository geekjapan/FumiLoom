package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/geekjapan/FumiLoom"
)

func TestBatchCLI(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{"旅.md": "# 港\n", "雪.txt": "雪\n", "photo.png": "unused"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var report, log bytes.Buffer
	if code := run(t.Context(), []string{"batch", "--jobs", "2", "--input-dir", src, "--output-dir", out, "--to", "html"}, &report, &log); code != 0 {
		t.Fatalf("code=%d %s", code, log.String())
	}
	var r []fumiloom.JobResult
	if err := json.Unmarshal(report.Bytes(), &r); err != nil || len(r) != 2 || r[0].From != "markdown" || r[1].From != "plaintext" {
		t.Fatalf("%v %s", err, report.Bytes())
	}
	for _, res := range r {
		if res.State != "completed" || res.Output == "" {
			t.Fatal(res)
		}
		if _, err := os.Stat(filepath.Join(out, res.Output)); err != nil {
			t.Fatal(err)
		}
	}
	if code := run(t.Context(), []string{"batch", "--input-dir", src, "--output-dir", out, "--to", "html"}, io.Discard, io.Discard); code == 0 {
		t.Fatal("existing publication replaced")
	}
}

func TestPinnedOutputParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows prevents renaming an open directory")
	}
	base := t.TempDir()
	dest := filepath.Join(base, "dest")
	moved := filepath.Join(base, "moved")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	input, err := os.Create(filepath.Join(base, "input"))
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	original := filepath.Join(dest, "book")
	if err := os.WriteFile(original, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	err = writeOutput(t.Context(), input, &imageInputs{}, original, true, func(w io.Writer) error {
		if err := os.Rename(dest, moved); err != nil {
			return err
		}
		if err := os.Mkdir(dest, 0700); err != nil {
			return err
		}
		if err := os.Mkdir(original, 0700); err != nil {
			return err
		}
		_, err := io.WriteString(w, "published")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(moved, "book"))
	if err != nil || string(b) != "published" {
		t.Fatalf("%q %v", b, err)
	}
	if st, err := os.Stat(original); err != nil || !st.IsDir() {
		t.Fatalf("replacement parent changed: %v", err)
	}
}
