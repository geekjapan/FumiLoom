package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		{"validate", input, "--from", "aozora", "--encoding", "guess"},
		{"validate", input, "--from", "plaintext", "--writing-mode", "sideways"},
		{"validate", input, "--from", "plaintext", "--writing-mode="},
		{"inspect", input, "--from", "plaintext", "--resource-root="},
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
			err = writeOutput(ctx, input, &imageInputs{}, path, false, func(w io.Writer) error {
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
			err = writeOutput(context.Background(), input, &imageInputs{}, path, true, func(w io.Writer) error {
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
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not provide POSIX filesystem FIFOs")
	}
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

func TestCommonEncodingAndBibliography(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manuscript")
	if err := os.WriteFile(path, []byte{0x82, 0xa0}, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{path, "--from", "plaintext", "--encoding", "shift_jis", "--strict",
		"--title", "本", "--author", "甲", "--author", "乙", "--language", "ja-JP",
		"--identifier", "book-1", "--modified", "2024-02-29T12:00:00Z"}
	code, output, diag := execute(append([]string{"inspect"}, args...)...)
	var d document.Document
	if code != 0 || diag != "" || json.Unmarshal([]byte(output), &d) != nil || len(d.Blocks) != 1 ||
		len(d.Blocks[0].Inlines) != 1 || d.Blocks[0].Inlines[0].Text != "あ" || d.Blocks[0].Span.End != 2 ||
		d.Metadata.Title != "本" || strings.Join(d.Metadata.Authors, ",") != "甲,乙" || d.Metadata.Language != "ja-JP" ||
		d.Metadata.Identifier != "book-1" || d.Metadata.Modified != "2024-02-29T12:00:00Z" {
		t.Fatalf("inspect: %d %s %s", code, output, diag)
	}
	if code, out, diag := execute(append([]string{"validate"}, args...)...); code != 0 || out != "" || diag != "" {
		t.Fatalf("validate: %d %s %s", code, out, diag)
	}
	outPath := filepath.Join(dir, "book.json")
	convertArgs := append(append([]string{"convert"}, args...), "--to", "json", "-o", outPath)
	if code, _, diag := execute(convertArgs...); code != 0 || diag != "" {
		t.Fatalf("convert: %d %s", code, diag)
	}
	converted, err := os.ReadFile(outPath)
	if err != nil || string(converted) != output {
		t.Fatal("convert and inspect disagree", err)
	}
	for _, flag := range [][]string{{"--author", " "}, {"--title", ""}, {"--title", "\vtitle"}, {"--title", "title\f"}, {"--author", "author\v"}, {"--identifier", "book\f"}, {"--language", "\vja"}, {"--identifier", " "}, {"--language", "ja_1"}} {
		code, out, diag := execute(append([]string{"validate", path, "--from", "plaintext", "--encoding", "cp932"}, flag...)...)
		if code != 2 || out != "" || diag == "" {
			t.Fatalf("invalid override %v: %d %q %q", flag, code, out, diag)
		}
	}
}

func TestFatalDiagnosticAfterWarning(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input")
	if err := os.WriteFile(input, []byte("［＃試験注記］\n\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"validate", "inspect", "convert"} {
		args := []string{command, input, "--from", "aozora", "--diagnostics-format", "json"}
		path := filepath.Join(dir, "book.html")
		if command == "convert" {
			args = append(args, "--to", "html", "-o", path)
		}
		code, out, diag := execute(args...)
		lines := strings.Split(strings.TrimSpace(diag), "\n")
		var warning, fatal document.Diagnostic
		if code != 3 || out != "" || len(lines) != 2 || json.Unmarshal([]byte(lines[0]), &warning) != nil ||
			json.Unmarshal([]byte(lines[1]), &fatal) != nil || warning.Severity != "warning" || fatal.Severity != "error" {
			t.Fatalf("%s: %d %q %q", command, code, out, diag)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s published a file: %v", command, err)
		}
	}
}

func TestUnpositionedValidationFailureAfterWarning(t *testing.T) {
	var buf bytes.Buffer
	warning := document.Diagnostic{Severity: "warning", Code: "unknown-annotation"}
	err := reportDiagnostics(&buf, "json", []document.Diagnostic{warning}, document.ErrInvalid)
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	var fatal map[string]any
	if !errors.Is(err, document.ErrInvalid) || len(lines) != 2 || json.Unmarshal([]byte(lines[1]), &fatal) != nil ||
		fatal["severity"] != "error" || fatal["code"] != "invalid-document" || fatal["span"] != nil {
		t.Fatal(err, buf.String())
	}
}

func TestImageAuthorityAcrossCommands(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "book.txt")
	note := "［＃試験画像（window.png）入る］"
	if err := os.WriteFile(input, []byte(note), 0600); err != nil {
		t.Fatal(err)
	}
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "window.png"), img.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "book.json")
	if err := os.WriteFile(output, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"inspect", "validate", "convert"} {
		args := []string{command, input, "--from", "aozora", "--writing-mode", "vertical", "--diagnostics-format", "json"}
		if command == "convert" {
			args = append(args, "--to", "json", "-o", output, "--force")
		}
		code, out, diag := execute(args...)
		var denial document.Diagnostic
		if code != 3 || out != "" || json.Unmarshal([]byte(diag), &denial) != nil ||
			denial.Code != "resource-root" || denial.Span != (document.Span{End: len(note)}) {
			t.Fatalf("%s without authority: %d %q %q", command, code, out, diag)
		}
		if command == "convert" {
			if got, err := os.ReadFile(output); err != nil || string(got) != "previous" {
				t.Fatalf("denial changed destination: %q, %v", got, err)
			}
		}
		code, out, diag = execute(append(args, "--resource-root", dir, "--strict")...)
		if code != 0 || diag != "" {
			t.Fatalf("%s with authority: %d %q", command, code, diag)
		}
		if command == "validate" {
			if out != "" {
				t.Fatal(out)
			}
			continue
		}
		if command == "convert" {
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			out = string(data)
		}
		var d document.Document
		if json.Unmarshal([]byte(out), &d) != nil || d.WritingMode != "vertical" || len(d.Resources) != 1 {
			t.Fatal(out)
		}
		r := d.Resources[0]
		if r.Path != "window.png" || r.Width != 3 || r.Height != 2 || r.MediaType != "image/png" || r.SHA256 != fmt.Sprintf("%x", sha256.Sum256(img.Bytes())) || strings.Contains(out, `"data":`) {
			t.Fatal(out)
		}
	}
}

func TestStrictOutputCapabilityPreservesFile(t *testing.T) {
	dir := t.TempDir()
	input, output := filepath.Join(dir, "book.txt"), filepath.Join(dir, "book.html")
	const before, note = "本文\n", "［＃改丁］"
	if err := os.WriteFile(input, []byte(before+note+"\n次章"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diag := execute("convert", input, "--from", "aozora", "--to", "html", "-o", output, "--force", "--strict", "--diagnostics-format", "json")
	var loss document.Diagnostic
	if code != 3 || out != "" || json.Unmarshal([]byte(diag), &loss) != nil || loss.Code != "FL-W-OUTPUT-RECTO" ||
		loss.Span != (document.Span{Start: len(before), End: len(before + note)}) {
		t.Fatalf("strict loss: %d %q %q", code, out, diag)
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != "previous" {
		t.Fatal(string(got), err)
	}
}

func TestForcePreservesReferencedImages(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "book.txt")
	picture := filepath.Join(dir, "picture.png")
	alias := filepath.Join(dir, "alias.png")
	unused := filepath.Join(dir, "unused.png")
	original, err := os.ReadFile("../../testdata/m2/assets/signal.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, []byte("［＃灯（picture.png）入る］"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{picture, unused} {
		if err := os.WriteFile(name, original, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(picture, alias); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"html", "epub", "json"} {
		args := []string{"convert", input, "--from", "aozora", "--resource-root", dir, "--to", format, "--force", "-o"}
		for _, dest := range []string{picture, alias} {
			code, _, diag := execute(append(args, dest)...)
			if code != 1 || !strings.Contains(diag, "input image") {
				t.Fatalf("%s to %s: code=%d diagnostics=%s", format, dest, code, diag)
			}
			for _, name := range []string{picture, alias} {
				if got, err := os.ReadFile(name); err != nil || !bytes.Equal(got, original) {
					t.Fatalf("%s changed after conversion to %s: %v", name, dest, err)
				}
			}
			src, err := os.Stat(picture)
			if err != nil {
				t.Fatal(err)
			}
			link, err := os.Stat(alias)
			if err != nil || !os.SameFile(src, link) {
				t.Fatalf("%s lost link: %v", format, err)
			}
		}
		if code, _, diag := execute(append(args, unused)...); code != 0 {
			t.Fatalf("%s to unreferenced file: code=%d diagnostics=%s", format, code, diag)
		}
	}
}

func TestMapInputProtection(t *testing.T) {
	dir := t.TempDir()
	mapPath := filepath.Join(dir, "map.tsv")
	textPath := filepath.Join(dir, "in.txt")
	mapText := "fumiloom-gaiji-v1\tself\t1\tMIT\nname:印\tU+2744\n"
	for path, body := range map[string]string{textPath: "※［＃印］", mapPath: mapText} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(dir, "link")
	if err := os.Link(mapPath, link); err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{mapPath, link} {
		code, _, diag := execute("convert", textPath, "--from", "aozora", "--to", "html", "--gaiji-map", mapPath, "--force", "-o", dest)
		got, err := os.ReadFile(dest)
		if code != 1 || !strings.Contains(diag, "gaiji map") || err != nil || string(got) != mapText {
			t.Fatal(code, diag, err, string(got))
		}
	}
	code, out, diag := execute("inspect", textPath, "--from", "aozora", "--gaiji-map", mapPath, "--strict")
	if code != 0 || diag != "" || !strings.Contains(out, "❄") || !strings.Contains(out, "sha256:") {
		t.Fatal(code, out, diag)
	}
	if code, _, _ := execute("inspect", textPath, "--from", "aozora", "--gaiji-map", textPath); code != 2 {
		t.Fatal(code)
	}
}

func TestZIPDispatchAndStrictProtection(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "book.zip")
	output := filepath.Join(dir, "saved.json")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("chapters/one.txt")
	if err != nil {
		t.Fatal(err)
	}
	const src = "朝［＃未知］"
	if _, err := io.WriteString(w, src); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"convert", input, "--from", "zip", "--entry", "chapters/one.txt", "--entry-format", "aozora", "--to", "json", "-o", output, "--force", "--diagnostics-format", "json"}
	if code, _, _ := execute(args...); code != 2 {
		t.Fatalf("missing ZIP encoding: %d", code)
	}
	args = append(args, "--encoding", "utf-8")
	if code, _, _ := execute(append(args, "--resource-root", dir)...); code != 2 {
		t.Fatalf("archive with external root: %d", code)
	}
	code, _, diag := execute(append(args, "--strict")...)
	var d document.Diagnostic
	if code != 3 || json.Unmarshal([]byte(diag), &d) != nil || d.Source != "chapters/one.txt" || d.Span != (document.Span{Start: len("朝"), End: len(src)}) {
		t.Fatal(code, diag)
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != "previous" {
		t.Fatal(err, string(got))
	}
	if code, _, diag := execute(args...); code != 0 {
		t.Fatal(code, diag)
	}
	got, err = os.ReadFile(output)
	var doc document.Document
	if err != nil || json.Unmarshal(got, &doc) != nil || doc.Source != "chapters/one.txt" {
		t.Fatal(err, string(got))
	}
}

func TestFormatsDiscovery(t *testing.T) {
	code, out, diag := execute("formats")
	var catalog map[string][]struct{ ID string }
	if code != 0 || diag != "" || json.Unmarshal([]byte(out), &catalog) != nil {
		t.Fatal(code, diag, out)
	}
	for kind, want := range map[string][]string{"readers": {"aozora", "plaintext", "markdown", "html", "xhtml", "json", "zip", "cbz"}, "writers": {"epub", "html", "markdown", "json", "txt"}} {
		got := map[string]bool{}
		for _, profile := range catalog[kind] {
			got[profile.ID] = true
		}
		for _, id := range want {
			if !got[id] {
				t.Errorf("%s missing %s", kind, id)
			}
		}
	}
}

func TestZIPJSONSourceCoordinates(t *testing.T) {
	for _, tc := range []struct {
		input, source string
		code, start   int
	}{
		{`{"schemaVersion":"0.5","metadata":{"title":"本","language":"ja"},"source":"original.txt","blocks":[{"type":"paragraph","span":{"start":120,"end":124},"inlines":[{"type":"unknown","text":"note","span":{"start":120,"end":124}}]}]}`, "original.txt", 0, 120},
		{`{"`, "saved.json", 3, 2},
	} {
		input := filepath.Join(t.TempDir(), "input.zip")
		var data bytes.Buffer
		archive := zip.NewWriter(&data)
		w, err := archive.Create("saved.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, tc.input); err != nil {
			t.Fatal(err)
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(input, data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		code, _, diagnostics := execute("validate", input, "--from", "zip", "--entry", "saved.json", "--entry-format", "json", "--encoding", "utf-8", "--diagnostics-format", "json")
		var d document.Diagnostic
		if code != tc.code || json.Unmarshal([]byte(diagnostics), &d) != nil || d.Source != tc.source || d.Span.Start != tc.start {
			t.Fatal(code, diagnostics)
		}
	}
}
