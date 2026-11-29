package writer_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/reader"
	"github.com/geekjapan/FumiLoom/writer"
)

func multiFormatSample() *document.Document {
	span := func(a, b int) document.Span { return document.Span{Start: a, End: b} }
	inline := func(kind, text string, pos int) document.Inline {
		return document.Inline{Type: kind, Text: text, Span: span(pos, pos+1)}
	}
	wrap := func(kind, href string, child document.Inline) document.Inline {
		return document.Inline{Type: kind, Href: href, Children: []document.Inline{child}, Span: child.Span}
	}
	paragraph := document.Block{Type: "paragraph", Span: span(1, 6), Inlines: []document.Inline{
		wrap("emphasis", "", wrap("strong", "", inline("code", "<&>", 1))),
		inline("softbreak", "\n", 2),
		wrap("link", "https://example.org/?a=1&b=2", inline("text", "site", 3)),
		wrap("link", "#heading-2", inline("text", "next", 4)),
		wrap("link", "local.txt", inline("text", "label", 5)),
	}}
	item := document.Block{Type: "item", Span: paragraph.Span, Children: []document.Block{paragraph}}
	list := document.Block{Type: "list", Ordered: true, Start: 0, Span: item.Span, Children: []document.Block{item}}
	d := sample()
	d.Blocks = []document.Block{
		{Type: "heading", Level: 1, Span: span(0, 1), Inlines: []document.Inline{inline("text", "first", 0)}},
		{Type: "quote", Span: list.Span, Children: []document.Block{list}},
		{Type: "code", Span: span(6, 7), Inlines: []document.Inline{inline("text", "<script>", 6)}},
		{Type: "rule", Span: span(7, 8)},
		{Type: "heading", Level: 1, Span: span(8, 9), Inlines: []document.Inline{inline("text", "second", 8)}},
		{Type: "heading", Level: 6, Span: span(9, 10), Inlines: []document.Inline{inline("text", "detail", 9)}},
	}
	return d
}

func TestMultiFormatBook(t *testing.T) {
	d := multiFormatSample()
	d.Source = "book.md"
	d.Blocks[1].Source = "note.md"
	for _, format := range []string{"html", "epub"} {
		t.Run(format, func(t *testing.T) {
			body := render(t, format, d)
			detail, nav := body, body
			prefix := ""
			if format == "epub" {
				z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
				if err != nil {
					t.Fatal(err)
				}
				read := func(name string) []byte {
					data, err := fs.ReadFile(z, "EPUB/"+name)
					if err != nil {
						t.Fatal(err)
					}
					return data
				}
				prefix = "chapter-2.xhtml"
				body, detail, nav = read("content.xhtml"), read(prefix), read("nav.xhtml")
			}
			for _, want := range []string{`<blockquote><ol start="0"><li><p><em><strong><code>&lt;&amp;&gt;</code></strong></em>` + "\n",
				`<a href="https://example.org/?a=1&amp;b=2">site</a><a href="` + prefix + `#heading-2">next</a>label</p>`,
				"<pre><code>&lt;script&gt;</code></pre>\n<hr/>"} {
				if !bytes.Contains(body, []byte(want)) {
					t.Errorf("body lacks %q", want)
				}
			}
			if !strings.Contains(string(detail), `<h6 id="heading-3">detail</h6>`) || !strings.Contains(string(nav), `>second</a><ol><li><a href="`+prefix+`#heading-3">detail`) {
				t.Error("heading or nested TOC missing")
			}
			ds := writer.Diagnostics(format, d)
			if len(ds) != 1 || ds[0].Source != "note.md" || ds[0].Code != "FL-W-OUTPUT-LINK" || ds[0].Span != (document.Span{Start: 5, End: 6}) {
				t.Fatalf("local link diagnostics: %+v", ds)
			}
		})
	}
}

func TestNestedDiagnosticSources(t *testing.T) {
	d := sample()
	d.Source = "main.md"
	span := document.Span{Start: 0, End: 1}
	note := document.Inline{Type: "warichu", Span: span, Children: []document.Inline{{Type: "text", Text: "注", Span: span}}}
	d.Blocks = []document.Block{
		{Type: "quote", Source: "notes.md", Span: span, Children: []document.Block{{Type: "paragraph", Span: span, Inlines: []document.Inline{note}}}},
		{Type: "quote", Span: span, Children: []document.Block{{Type: "boundary", BreakKind: "column", Span: span, Inlines: []document.Inline{}}}},
	}
	for _, format := range []string{"html", "epub"} {
		ds := writer.Diagnostics(format, d)
		if len(ds) != 2 || ds[0].Code != "FL-W-OUTPUT-WARICHU" || ds[0].Source != "notes.md" || ds[1].Code != "FL-W-OUTPUT-COLUMN" || ds[1].Source != "main.md" || ds[0].Span != span || ds[1].Span != span {
			t.Fatalf("%s diagnostic origin: %+v", format, ds)
		}
	}
}

func TestJSONResourceIdentity(t *testing.T) {
	d := sample()
	name := "picture.png"
	d.Resources = []document.Resource{{ID: document.ResourceID(name), Path: name}}
	var buf bytes.Buffer
	for _, data := range [][]byte{nil, {1}} {
		d.Resources[0].Data = data
		if err := writer.Write(t.Context(), &buf, "json", d); !errors.Is(err, document.ErrInvalid) || buf.Len() != 0 {
			t.Fatalf("unresolved descriptor: %v, %d bytes", err, buf.Len())
		}
	}
	r := &d.Resources[0]
	r.MediaType, r.SHA256, r.Width, r.Height, r.Data = "image/png", strings.Repeat("a", 64), 1, 1, nil
	got, _, err := reader.ReadJSON(t.Context(), bytes.NewReader(render(t, "json", d)))
	if err != nil || len(got.Resources) != 1 || got.Resources[0].SHA256 != r.SHA256 {
		t.Fatalf("serialized descriptor: %+v, %v", got, err)
	}
}
