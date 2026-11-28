package writer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/writer"
)

func TestTypographyAndBoundaryDiagnostics(t *testing.T) {
	d := sample()
	d.WritingMode = "vertical"
	d.Blocks[1].Layout = &document.BlockLayout{WritingMode: "horizontal", Indent: 2, Raise: 1, Align: "end"}
	d.Blocks[1].Inlines[0].Layout = &document.InlineLayout{Combine: true, Bold: true, Emphasis: "dot"}
	for i, kind := range []string{"page", "recto", "column"} {
		d.Blocks = append(d.Blocks, document.Block{Type: "boundary", BreakKind: kind, Span: document.Span{Start: 26 + i, End: 27 + i}, Inlines: []document.Inline{}})
	}
	markup := string(render(t, "html", d))
	for _, want := range []string{`class="vertical-rl"`, `class="horizontal-tb" style="margin-inline-start:2em;margin-inline-end:1em;text-align:end;"`, `<span class="combine bold dot"><ruby>`, `<div class="break-column"></div>`, `href="#heading-1"`, "text-combine-upright: all", "text-emphasis-style: filled dot"} {
		if !strings.Contains(markup, want) {
			t.Errorf("missing %q", want)
		}
	}
	html, epub := writer.Diagnostics("html", d), writer.Diagnostics("epub", d)
	if len(html) != 2 || html[0].Code != "FL-W-OUTPUT-RECTO" || html[0].Span != d.Blocks[3].Span || len(epub) != 1 || epub[0] != html[1] || epub[0].Code != "FL-W-OUTPUT-COLUMN" || epub[0].Span != d.Blocks[4].Span || len(writer.Diagnostics("json", d)) != 0 {
		t.Fatalf("unexpected diagnostics: HTML %v, EPUB %v", html, epub)
	}
}

func TestImageEmbeddingAndPublicWriterValidation(t *testing.T) {
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	d := sample()
	path := "pictures/test.png"
	r := document.Resource{ID: document.ResourceID(path), Path: path, MediaType: "image/png", Width: 3, Height: 2, Data: pngData.Bytes(), SHA256: fmt.Sprintf("%x", sha256.Sum256(pngData.Bytes()))}
	d.Resources = []document.Resource{r}
	in := document.Inline{Type: "image", ResourceID: r.ID, Text: "<絵>", Span: document.Span{Start: 26, End: 28}}
	d.Blocks = append(d.Blocks, document.Block{Type: "image", Inlines: []document.Inline{in}, Span: in.Span})
	in.Width, in.Height = 6, 4
	in.Span = document.Span{Start: 28, End: 30}
	d.Blocks = append(d.Blocks, document.Block{Type: "paragraph", Inlines: []document.Inline{in}, Span: in.Span})
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(r.Data)
	markup := string(render(t, "html", d))
	for _, want := range []string{`<figure><img src="` + src + `" alt="&lt;絵&gt;" width="3" height="2"/></figure>`, `<p><img src="` + src + `" alt="&lt;絵&gt;" width="6" height="4"/></p>`} {
		if !strings.Contains(markup, want) {
			t.Errorf("HTML did not retain image use %q", want)
		}
	}
	book := render(t, "epub", d)
	z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
	if err != nil {
		t.Fatal(err)
	}
	href := "images/" + r.ID + ".png"
	data, err := fs.ReadFile(z, "EPUB/"+href)
	if err != nil || !bytes.Equal(data, r.Data) {
		t.Fatalf("packaged image changed: %v", err)
	}
	chapter, err := fs.ReadFile(z, "EPUB/content.xhtml")
	if err != nil || strings.Count(string(chapter), `src="`+href+`"`) != 2 {
		t.Fatalf("incorrect packaged image references: %v", err)
	}
	d.Resources[0].Data = []byte("<script/>")
	d.Resources[0].SHA256 = fmt.Sprintf("%x", sha256.Sum256(d.Resources[0].Data))
	for _, format := range []string{"html", "epub"} {
		var dst bytes.Buffer
		if err := writer.Write(context.Background(), &dst, format, d); err == nil || dst.Len() != 0 {
			t.Errorf("%s accepted corrupt PNG or wrote early", format)
		}
	}
}
