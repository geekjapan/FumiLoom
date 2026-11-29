package writer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/writer"
)

func sample() *document.Document {
	return &document.Document{
		SchemaVersion: document.SchemaVersion,
		Metadata:      document.Metadata{Title: "夜 & <光>", Authors: []string{"一 & two", "二"}, Identifier: "id:<光>", Language: "ja", Modified: "2024-02-29T23:59:59Z"},
		Blocks: []document.Block{
			{Type: "heading", Span: document.Span{Start: 0, End: 3}, Inlines: []document.Inline{
				{Type: "text", Text: "章", Span: document.Span{Start: 0, End: 3}},
			}},
			{Type: "paragraph", Span: document.Span{Start: 4, End: 26}, Inlines: []document.Inline{
				{Type: "ruby", Text: "光", Reading: "ひかり", Span: document.Span{Start: 4, End: 18}},
				{Type: "unknown", Text: "<script>", Span: document.Span{Start: 18, End: 26}},
			}},
		},
	}
}

func render(t *testing.T, format string, d *document.Document) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := writer.Write(context.Background(), &b, format, d); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFormatsPreserveDocument(t *testing.T) {
	d := sample()
	var got document.Document
	if err := json.Unmarshal(render(t, "json", d), &got); err != nil || !reflect.DeepEqual(d, &got) {
		t.Fatalf("IR JSON changed document: %#v, err %v", got, err)
	}
	html := render(t, "html", d)
	for _, want := range []string{"<title>夜 &amp; &lt;光&gt;</title>", `<h1 id="heading-1">章</h1>`, `<meta name="author" content="一 &amp; two"/><meta name="author" content="二"/>`, `<meta name="dcterms.identifier" content="id:&lt;光&gt;"/>`, `<meta name="dcterms.modified" content="2024-02-29T23:59:59Z"/>`, "<p><ruby>光<rt>ひかり</rt></ruby>&lt;script&gt;</p>"} {
		if !strings.Contains(string(html), want) {
			t.Errorf("HTML missing %q", want)
		}
	}
	book := render(t, "epub", d)
	if !bytes.Equal(book, render(t, "epub", d)) {
		t.Fatal("same IR generated different EPUBs")
	}
	z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := fs.ReadFile(z, "EPUB/book.opf")
	if err != nil || !bytes.Contains(pkg, []byte(`<dc:identifier id="book-id">id:&lt;光&gt;</dc:identifier>`)) || !bytes.Contains(pkg, []byte("<dc:creator>一 &amp; two</dc:creator><dc:creator>二</dc:creator>")) {
		t.Fatalf("EPUB bibliography: %s, %v", pkg, err)
	}
	for _, f := range z.File {
		if got := f.Modified.Format("2006-01-02T15:04:05Z07:00"); got != "1980-01-01T00:00:00Z" {
			t.Errorf("%s timestamp %s", f.Name, got)
		}
	}
	if z.File[0].Name != "mimetype" || z.File[0].Method != zip.Store ||
		binary.LittleEndian.Uint16(book[28:30]) != 0 || string(book[38:58]) != "application/epub+zip" {
		t.Fatal("EPUB first local ZIP header must store bare mimetype")
	}
	f, err := z.Open("EPUB/content.xhtml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	content, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<link rel="stylesheet" href="book.css"/>`, `<h1 id="heading-1">章</h1>`, "<p><ruby>光<rt>ひかり</rt></ruby>&lt;script&gt;</p>"} {
		if !bytes.Contains(content, []byte(want)) {
			t.Errorf("chapter missing %q", want)
		}
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return 0, nil }

func TestPublicationModified(t *testing.T) {
	d := sample()
	for _, modified := range []string{d.Metadata.Modified, ""} {
		d.Metadata.Modified = modified
		want := modified
		if modified == "" {
			want = "1980-01-01T00:00:00Z"
			if bytes.Contains(render(t, "json", d), []byte(`"modified"`)) {
				t.Fatal("unspecified timestamp present in IR JSON")
			}
		}
		book := render(t, "epub", d)
		z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := fs.ReadFile(z, "EPUB/book.opf")
		if err != nil || !bytes.Contains(pkg, []byte(`<meta property="dcterms:modified">`+want+"</meta>")) {
			t.Fatalf("OPF missing expected %s timestamp, err %v", want, err)
		}
	}
	for _, bad := range []string{"2024-02-30T12:34:56Z", "2024-01-01T00:00:00.1Z", "2024-01-01T00:00:00+00:00", "0000-01-01T00:00:00Z", "2024-01-01T00:00:60Z"} {
		d.Metadata.Modified = bad
		var b bytes.Buffer
		if err := writer.Write(context.Background(), &b, "epub", d); !errors.Is(err, document.ErrInvalid) || b.Len() != 0 {
			t.Errorf("timestamp %q produced %d bytes, err %v", bad, b.Len(), err)
		}
	}
}

func TestErrors(t *testing.T) {
	d := sample()
	for _, format := range []string{"epub", "html", "json"} {
		if err := writer.Write(context.Background(), shortWriter{}, format, d); !errors.Is(err, io.ErrShortWrite) {
			t.Errorf("%s short write: got %v", format, err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := writer.Write(ctx, io.Discard, format, d); !errors.Is(err, context.Canceled) {
			t.Errorf("%s canceled write: got %v", format, err)
		}
	}
	if err := writer.Write(context.Background(), io.Discard, "pdf", d); err == nil {
		t.Error("accepted unsupported format")
	}
	d.Blocks[1].Inlines[0].Reading = ""
	var b bytes.Buffer
	if err := writer.Write(context.Background(), &b, "epub", d); !errors.Is(err, document.ErrInvalid) || b.Len() != 0 {
		t.Fatalf("invalid IR produced %d bytes, err %v", b.Len(), err)
	}
}

func TestEPUBCheck(t *testing.T) {
	checker := "epubcheck"
	var args []string
	if jar := os.Getenv("EPUBCHECK_JAR"); jar != "" {
		checker = "java"
		args = []string{"-jar", jar}
	} else if _, err := exec.LookPath(checker); err != nil {
		t.Skip("EPUBCheck executable unavailable")
	}
	for name, d := range map[string]*document.Document{
		"annotated":    sample(),
		"advanced":     advancedSample(),
		"multi-format": multiFormatSample(),
		"empty":        {SchemaVersion: document.SchemaVersion, Metadata: document.Metadata{Title: "空", Language: "ja"}, Blocks: []document.Block{}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "book.epub")
			if err := os.WriteFile(path, render(t, "epub", d), 0600); err != nil {
				t.Fatal(err)
			}
			result, err := exec.Command(checker, append(args, "--failonwarnings", path)...).CombinedOutput()
			if err != nil {
				t.Fatalf("EPUBCheck: %v\n%s", err, result)
			}
			t.Log(string(result))
		})
	}
}

func TestHeadingBreakAndLegacyDocument(t *testing.T) {
	d := sample()
	d.Blocks = d.Blocks[:1]
	b := &d.Blocks[0]
	b.Level = 2
	b.Span.End = 7
	b.Inlines = append(b.Inlines, document.Inline{Type: "break", Text: "\n", Span: document.Span{Start: 3, End: 4}}, document.Inline{Type: "text", Text: "日", Span: document.Span{Start: 4, End: 7}})
	if !bytes.Contains(render(t, "html", d), []byte(`<h2 id="heading-1">章<br/>日</h2>`)) {
		t.Fatal("lost heading level or break")
	}
	d.SchemaVersion = "0.1"
	d.Metadata.Authors, d.Metadata.Identifier = nil, ""
	b.Level, b.Inlines = 0, b.Inlines[:1]
	if !bytes.Contains(render(t, "html", d), []byte("<h1>章</h1>")) {
		t.Fatal("legacy heading lost")
	}
}
