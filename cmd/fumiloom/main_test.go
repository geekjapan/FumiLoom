package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func execute(args ...string) (code int, output, diagnostics string) {
	var stdout, stderr bytes.Buffer
	code = run(context.Background(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestCommands(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.txt")
	if err := os.WriteFile(input, []byte("冬の窓。［＃試験用の未知注記］\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"version"}, {"help"}, {"--help"}} {
		if code, out, diag := execute(args...); code != 0 || out == "" || diag != "" {
			t.Fatalf("%v: %d %q %q", args, code, out, diag)
		}
	}
	for _, args := range [][]string{
		nil, {"missing"}, {"version", input}, {"validate", input},
		{"convert", input, "--from", "plaintext", "--to", "json"},
		{"inspect", input, "--from", "aozora", "--format", "html"},
		{"validate", input, "--from", "aozora", "--encoding", "shift_jis"},
		{"validate", input, "--from", "plaintext", "--force"},
		{"validate", input, "--from", "plaintext", input},
	} {
		if code, _, diag := execute(args...); code != 2 || diag == "" {
			t.Errorf("%v: %d %q", args, code, diag)
		}
	}
	if code, _, _ := execute("validate", input+".missing", "--from", "aozora"); code != 1 {
		t.Errorf("missing input: %d", code)
	}
	code, out, diag := execute("inspect", "--format", "json", "--from", "aozora", input)
	if code != 0 || !json.Valid([]byte(out)) || diag == "" {
		t.Fatalf("inspect: %d %q %q", code, out, diag)
	}
	code, out, diag = execute("validate", input, "--from", "aozora", "--strict", "--diagnostics-format", "json")
	var d document.Diagnostic
	if code != 3 || out != "" || json.Unmarshal([]byte(diag), &d) != nil || d.Code == "" || d.Span.End <= d.Span.Start {
		t.Fatalf("strict validate: %d %q %q", code, out, diag)
	}

	output := filepath.Join(dir, "book.json")
	args := []string{"convert", input, "--from", "aozora", "--to", "json", "-o", output}
	if code, _, _ := execute(append(args, "--strict")...); code != 3 {
		t.Fatalf("strict convert: %d", code)
	}
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("strict output exists: %v", err)
	}
	if code, out, diag := execute(args...); code != 0 || out != "" || diag == "" {
		t.Fatalf("convert: %d %q %q", code, out, diag)
	}
	got, err := os.ReadFile(output)
	if err != nil || !json.Valid(got) {
		t.Fatalf("invalid output: %q, %v", got, err)
	}
	if err := os.WriteFile(output, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := execute(args...); code != 1 {
		t.Fatalf("no-clobber: %d", code)
	}
	if code, _, _ := execute(append(args, "--force", "--strict")...); code != 3 {
		t.Fatalf("failed replacement: %d", code)
	}
	got, err = os.ReadFile(output)
	if err != nil || string(got) != "previous" {
		t.Fatalf("lost previous file: %q, %v", got, err)
	}
	if code, _, _ := execute(append(args, "--force")...); code != 0 {
		t.Fatalf("force: %d", code)
	}
	if got, err = os.ReadFile(output); err != nil || !json.Valid(got) {
		t.Fatalf("force output: %q, %v", got, err)
	}
}

func TestInvalidUTF8(t *testing.T) {
	input := filepath.Join(t.TempDir(), "invalid")
	if err := os.WriteFile(input, []byte{0xff}, 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diag := execute("validate", input, "--from", "plaintext", "--diagnostics-format", "json")
	var d document.Diagnostic
	if code != 3 || out != "" || json.Unmarshal([]byte(diag), &d) != nil || d.Severity != "error" || d.Message == "" {
		t.Fatalf("invalid UTF-8: %d %q %q", code, out, diag)
	}
}

func TestInputAliases(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input")
	const source = "原文。"
	if err := os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"input", "link", "symlink"} {
		t.Run(name, func(t *testing.T) {
			output := filepath.Join(dir, name)
			if name == "link" {
				if err := os.Link(input, output); err != nil {
					t.Skipf("hard links unavailable: %v", err)
				}
			}
			if name == "symlink" {
				if err := os.Symlink(input, output); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			code, _, diag := execute("convert", input, "--from", "plaintext", "--to", "json", "--output", output, "--force")
			if code != 1 || diag == "" {
				t.Fatalf("protected input: %d %q", code, diag)
			}
			if got, err := os.ReadFile(output); err != nil || string(got) != source {
				t.Fatalf("input alias overwritten: %q %v", got, err)
			}
		})
	}
}

func TestUnpublishedOutput(t *testing.T) {
	for _, name := range []string{"late destination", "cancel"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			input, err := os.Create(filepath.Join(dir, "source"))
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			path := filepath.Join(dir, "output")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			err = writeOutput(ctx, input, path, false, func(w io.Writer) error {
				if _, err := io.WriteString(w, "converted"); err != nil {
					return err
				}
				if name == "cancel" {
					cancel()
					return nil
				}
				return os.WriteFile(path, []byte("other writer"), 0600)
			})
			if name == "cancel" {
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancel returned %v", err)
				}
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("canceled output: %v", err)
				}
			} else if !errors.Is(err, os.ErrExist) {
				t.Fatalf("late destination returned %v", err)
			} else if got, err := os.ReadFile(path); err != nil || string(got) != "other writer" {
				t.Errorf("lost competing output: %q %v", got, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".fumiloom-") {
					t.Errorf("leftover temporary file: %s", entry.Name())
				}
			}
		})
	}
}

func TestForceRejectsDestinationSwappedToInputLink(t *testing.T) {
	for _, tc := range []struct {
		name string
		link func(string, string) error
	}{{"hardlink", os.Link}, {"symlink", os.Symlink}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			input, err := os.Create(filepath.Join(dir, "source"))
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			path := filepath.Join(dir, "output")
			if err := os.WriteFile(path, []byte("previous"), 0600); err != nil {
				t.Fatal(err)
			}
			alias := filepath.Join(dir, "alias")
			if err := tc.link(input.Name(), alias); err != nil {
				t.Skipf("link unavailable: %v", err)
			}
			err = writeOutput(context.Background(), input, path, true, func(w io.Writer) error {
				if _, err := io.WriteString(w, "replacement"); err != nil {
					return err
				}
				if err := os.Rename(alias, path); err != nil {
					t.Fatal(err)
				}
				return nil
			})
			if err == nil {
				t.Fatal("replaced destination link")
			}
			in, err := input.Stat()
			if err != nil {
				t.Fatal(err)
			}
			out, err := os.Stat(path)
			if err != nil || !os.SameFile(in, out) {
				t.Fatalf("destination link lost: %v", err)
			}
		})
	}
}

func TestInputFIFO(t *testing.T) {
	mkfifo, err := exec.LookPath("mkfifo")
	if err != nil {
		t.Skip("mkfifo unavailable")
	}
	path := filepath.Join(t.TempDir(), "pipe")
	if out, err := exec.Command(mkfifo, path).CombinedOutput(); err != nil {
		t.Fatalf("mkfifo: %v: %s", err, out)
	}
	code, output, diag := execute("validate", path, "--from", "plaintext")
	if code != 1 || output != "" || !strings.Contains(diag, "regular file") {
		t.Fatalf("FIFO: %d %q %q", code, output, diag)
	}
}

func TestCanceledCommand(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input")
	if err := os.WriteFile(input, []byte("原文"), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "book.json")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var diag bytes.Buffer
	code := run(ctx, []string{"convert", input, "--from", "plaintext", "--to", "json", "-o", output}, io.Discard, &diag)
	if code != 1 || !strings.Contains(diag.String(), context.Canceled.Error()) {
		t.Fatalf("canceled: %d %q", code, diag.String())
	}
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled output: %v", err)
	}
}

func TestPublicationTimestamp(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "source")
	if err := os.WriteFile(input, []byte("星"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "book.epub")
	args := []string{"convert", input, "--from", "plaintext", "--to", "epub", "-o", path, "--modified"}
	for _, value := range []string{"", "0000-01-01T00:00:00Z", "2025-02-29T00:00:00Z", "2024-02-29T00:00:00.1Z", "2024-02-29T00:00:00+00:00"} {
		if code, _, diag := execute(append(args, value)...); code != 2 || diag == "" {
			t.Fatalf("invalid timestamp %q: %d %q", value, code, diag)
		}
	}
	const value = "2024-02-29T12:00:00Z"
	if code, _, diag := execute(append(args, value)...); code != 0 {
		t.Fatalf("timestamp: %d %q", code, diag)
	}
	book, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	files, err := fs.Glob(book, "*/*.opf")
	if err != nil || len(files) != 1 {
		t.Fatalf("package document: %v %v", files, err)
	}
	opf, err := fs.ReadFile(book, files[0])
	if err != nil || !bytes.Contains(opf, []byte(`<meta property="dcterms:modified">`+value+"</meta>")) {
		t.Fatalf("package modification time missing: %s %v", opf, err)
	}
}
