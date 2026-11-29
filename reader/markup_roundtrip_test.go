package reader_test

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/reader"
	"github.com/geekjapan/FumiLoom/writer"
)

func TestMarkupWriterReinput(t *testing.T) {
	d, ds, e := reader.ReadMarkup(t.Context(), strings.NewReader("<p>上</p><h1>景</h1><h3>夜</h3><ul><li>港</li></ul>"), "html", "")
	if e != nil || len(ds) != 0 {
		t.Fatal(ds, e)
	}
	var html, epub bytes.Buffer
	if e := writer.Write(t.Context(), &html, "html", d); e != nil {
		t.Fatal(e)
	}
	for _, format := range []string{"html", "xhtml"} {
		back, ds, e := reader.ReadMarkup(t.Context(), bytes.NewReader(html.Bytes()), format, "")
		if e != nil || len(ds) > 0 {
			t.Fatal(ds, e)
		}
		if len(back.Blocks) != 4 || back.Blocks[1].Level != 1 || back.Blocks[2].Level != 3 || back.Blocks[3].Children[0].Children[0].Inlines[0].Text != "港" {
			t.Fatalf("%+v", back.Blocks)
		}
	}
	if e := writer.Write(t.Context(), &epub, "epub", d); e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(epub.Bytes()), int64(epub.Len()))
	if e != nil {
		t.Fatal(e)
	}
	f, e := z.Open("EPUB/content.xhtml")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	back, ds, e := reader.ReadMarkup(t.Context(), f, "xhtml", "")
	if e != nil || len(ds) != 1 || ds[0].Severity != "warning" || ds[0].Span.End <= ds[0].Span.Start || back.Blocks[0].Inlines[0].Text != "上" {
		t.Fatal(ds, e)
	}
}
func TestMarkupAuthoredNavigationAndStyles(t *testing.T) {
	input := "<html><head><style>p { color: navy }</style></head><body><nav aria-label='目次'><ol><li><a href='#heading-1'>著者の説明</a></li></ol></nav><main id='book-start'><h1>題</h1></main></body></html>"
	d, ds, e := reader.ReadMarkup(t.Context(), strings.NewReader(input), "html", "")
	if e != nil || len(ds) != 2 {
		t.Fatal(ds, e)
	}
	ns := d.Blocks[0].Children[0].Children[0].Inlines
	if len(d.Blocks) != 2 || ns[0].PlainText() != "著者の説明" || ns[0].Href != "#heading-1" {
		t.Fatal(d.Blocks)
	}
}
