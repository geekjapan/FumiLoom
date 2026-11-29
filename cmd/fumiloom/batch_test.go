package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/geekjapan/FumiLoom/gaiji"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/iotest"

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

func TestBatchOptionExitCodes(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	input := filepath.Join(src, "one.md")
	if err := os.WriteFile(input, []byte("# One"), 0600); err != nil {
		t.Fatal(err)
	}
	mapping := filepath.Join(src, "invalid.tsv")
	if err := os.WriteFile(mapping, []byte("not a map"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"--writing-mode", "diagonal"}, 2}, {[]string{"--language", "!"}, 2},
		{[]string{"--gaiji-map", mapping}, 2}, {[]string{"--gaiji-map", filepath.Join(src, "absent.tsv")}, 1},
	} {
		args := append([]string{"batch", "--output-dir", out, "--to", "html"}, tc.args...)
		var json bytes.Buffer
		if got := run(t.Context(), append(args, input), &json, io.Discard); got != tc.want || json.Len() != 0 {
			t.Fatalf("%v returned %d report %s", args, got, json.Bytes())
		}
	}
}

func TestMapReadFailureIsExecutionError(t *testing.T) {
	for _, cause := range []error{io.ErrUnexpectedEOF, context.Canceled, context.DeadlineExceeded} {
		_, err := gaiji.Load(t.Context(), iotest.ErrReader(cause))
		if err == nil || mapExitCode(err) != 1 {
			t.Fatalf("%v classified as invalid map: %v", cause, err)
		}
	}
}
