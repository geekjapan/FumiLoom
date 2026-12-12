package writer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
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
	in.Type, in.Text = "gaiji", ""
	in.Gaiji = &document.Gaiji{Description: "<印>", Raw: "※［＃印］", Status: "image", Provenance: "test"}
	d.Blocks[len(d.Blocks)-1].Inlines = []document.Inline{in}
	for _, size := range []struct {
		width, height int
		class         string
	}{{6, 4, "gaiji-image"}, {0, 0, "gaiji-image gaiji-default-size"}} {
		d.Blocks[len(d.Blocks)-1].Inlines[0].Width = size.width
		d.Blocks[len(d.Blocks)-1].Inlines[0].Height = size.height
		for _, format := range []string{"html", "epub"} {
			body := render(t, format, d)
			source := src
			if format == "epub" {
				archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
				if err != nil {
					t.Fatal(err)
				}
				body, err = fs.ReadFile(archive, "EPUB/content.xhtml")
				if err != nil {
					t.Fatal(err)
				}
				source = href
			}
			width, height := size.width, size.height
			if width == 0 {
				width, height = 3, 2
			}
			want := fmt.Sprintf(`<img class="%s" src="%s" alt="&lt;印&gt;" width="%d" height="%d"/>`, size.class, source, width, height)
			if !bytes.Contains(body, []byte(want)) {
				t.Errorf("%s missing %q", format, want)
			}
		}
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

func advancedSample() *document.Document {
	d := sample()
	d.WritingMode = "vertical"
	inline := func(text string, at int) document.Inline {
		return document.Inline{Type: "text", Text: text, Span: document.Span{Start: at, End: at + 1}}
	}
	d.Blocks[1].Inlines = []document.Inline{
		{Type: "group", Layout: &document.InlineLayout{Combine: true}, Span: document.Span{Start: 4, End: 9}, Children: []document.Inline{
			inline("1", 4),
			{Type: "ruby", Reading: "に", Children: []document.Inline{inline("2", 6)}, Span: document.Span{Start: 5, End: 9}},
		}},
		{Type: "warichu", Span: document.Span{Start: 9, End: 12}, Children: []document.Inline{
			inline("前", 9), {Type: "break", Text: "\n", Span: document.Span{Start: 10, End: 11}}, inline("後", 11),
		}},
		{Type: "kanbun", Reading: "ス", Text: "レ", Children: []document.Inline{inline("記", 12)}, Span: document.Span{Start: 12, End: 15}},
		{Type: "gaiji", Gaiji: &document.Gaiji{Raw: "※［＃字］", Status: "resolved", Value: "葛\U000E0100", Provenance: "test"}, Span: document.Span{Start: 15, End: 16}},
		{Type: "gaiji", Gaiji: &document.Gaiji{Raw: "※［＃<字>］", Status: "preserved"}, Span: document.Span{Start: 16, End: 17}},
		{Type: "warichu", Children: []document.Inline{inline("小字", 18)}, Span: document.Span{Start: 17, End: 20}},
	}
	return d
}

func TestAdvancedInlines(t *testing.T) {
	d := advancedSample()
	for _, format := range []string{"html", "epub"} {
		markup := render(t, format, d)
		if format == "epub" {
			z, err := zip.NewReader(bytes.NewReader(markup), int64(len(markup)))
			if err != nil {
				t.Fatal(err)
			}
			markup, err = fs.ReadFile(z, "EPUB/content.xhtml")
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, want := range []string{
			`<span class="combine combine-group"><span class="combine-content">1<ruby>2<rt>に</rt></ruby></span></span>`,
			`<span class="warichu">前<br/>後</span>`,
			`<span class="kanbun"><span class="kanbun-base">記</span><span class="okurigana">ス</span><span class="kaeriten">レ</span></span>`,
			"葛\U000E0100※［＃&lt;字&gt;］",
		} {
			if !bytes.Contains(markup, []byte(want)) {
				t.Errorf("%s missing %q", format, want)
			}
		}
		ds := writer.Diagnostics(format, d)
		if len(ds) != 1 || ds[0].Code != "FL-W-OUTPUT-WARICHU" || ds[0].Span != d.Blocks[1].Inlines[5].Span {
			t.Errorf("%s diagnostics %v", format, ds)
		}
	}
	if ds := writer.Diagnostics("json", d); len(ds) != 0 {
		t.Fatal(ds)
	}
}

func TestWarichuBreakInsideCombinedGroup(t *testing.T) {
	d := advancedSample()
	note := &d.Blocks[1].Inlines[1]
	d.Blocks[1].Inlines = d.Blocks[1].Inlines[:2]
	note.Children = []document.Inline{{
		Type: "group", Layout: &document.InlineLayout{Combine: true},
		Span: note.Span, Children: note.Children,
	}}
	for _, ordinaryBreak := range []bool{false, true} {
		if ordinaryBreak {
			mark := document.Span{Start: note.Span.End, End: note.Span.End + 1}
			note.Children = append(note.Children, document.Inline{Type: "break", Text: "\n", Span: mark})
			note.Span.End = mark.End
		}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		for _, format := range []string{"html", "epub"} {
			ds := writer.Diagnostics(format, d)
			if len(ds) != 1 || ds[0].Code != "FL-W-OUTPUT-WARICHU-COMBINE" || ds[0].Span != note.Span {
				t.Errorf("%s ordinary break %t: %v", format, ordinaryBreak, ds)
			}
		}
		if ds := writer.Diagnostics("json", d); len(ds) != 0 {
			t.Fatal(ds)
		}
	}
}

func TestDiagnosticsRejectCyclicIR(t *testing.T) {
	d := advancedSample()
	group := &d.Blocks[1].Inlines[0]
	group.Children = d.Blocks[1].Inlines[:1]
	if ds := writer.Diagnostics("html", d); len(ds) != 0 {
		t.Fatal(ds)
	}
}

func TestWarichuBreakFormattingContext(t *testing.T) {
	for _, tc := range []struct {
		name, mode, kind, code string
		layout                 *document.InlineLayout
		onBreak                bool
	}{
		{"horizontal group", "horizontal", "group", "FL-W-OUTPUT-WARICHU-BOX", &document.InlineLayout{WritingMode: "horizontal"}, false},
		{"vertical styled break", "horizontal", "", "FL-W-OUTPUT-WARICHU-BOX", &document.InlineLayout{WritingMode: "vertical"}, true},
		{"ruby", "vertical", "ruby", "FL-W-OUTPUT-WARICHU-BOX", nil, false},
		{"kanbun", "vertical", "kanbun", "FL-W-OUTPUT-WARICHU-BOX", nil, false},
		{"inner warichu owns break", "vertical", "warichu", "FL-W-OUTPUT-WARICHU", nil, false},
		{"combined break in vertical flow", "vertical", "", "FL-W-OUTPUT-WARICHU-COMBINE", &document.InlineLayout{Combine: true}, true},
		{"combined break in horizontal flow", "horizontal", "", "", &document.InlineLayout{Combine: true}, true},
		{"transparent styled break", "vertical", "", "", &document.InlineLayout{Bold: true, Emphasis: "dot"}, true},
		{"transparent styled group", "vertical", "group", "", &document.InlineLayout{Bold: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := advancedSample()
			block := &d.Blocks[1]
			block.Layout = &document.BlockLayout{WritingMode: tc.mode}
			block.Inlines = block.Inlines[1:2]
			note := &block.Inlines[0]
			br := note.Children[1]
			if tc.onBreak {
				br.Layout = tc.layout
				note.Children[1] = br
			} else {
				wrap := document.Inline{Type: tc.kind, Span: br.Span, Layout: tc.layout, Children: []document.Inline{br}}
				if tc.kind == "ruby" || tc.kind == "kanbun" {
					wrap.Reading = "よ"
				}
				note.Children[1] = wrap
			}
			if err := d.Validate(); err != nil {
				t.Fatal(err)
			}
			for _, format := range []string{"html", "epub"} {
				ds := writer.Diagnostics(format, d)
				if tc.code == "" {
					if len(ds) != 0 {
						t.Errorf("%s unexpected %#v", format, ds)
					}
				} else if len(ds) != 1 || ds[0].Code != tc.code || ds[0].Span != note.Span {
					t.Errorf("%s diagnostics %#v", format, ds)
				}
			}
		})
	}
}

func TestWebNovelRoles(t *testing.T) {
	d := &document.Document{SchemaVersion: document.SchemaVersion, Metadata: document.Metadata{Title: "章", Language: "ja"}}
	for i, role := range []string{"running-head", "preface", "", "afterword"} {
		span := document.Span{Start: i * 4, End: i*4 + 3}
		d.Blocks = append(d.Blocks, document.Block{
			Type: "paragraph", Role: role, Span: span,
			Inlines: []document.Inline{{Type: "text", Text: "文", Span: span}},
		})
	}
	d.Blocks[0].Layout = &document.BlockLayout{Align: "center", WritingMode: "horizontal"}
	for _, format := range []string{"html", "epub"} {
		ds := writer.Diagnostics(format, d)
		if len(ds) != 2 || ds[0].Code != "FL-W-OUTPUT-PAGE-CENTER" || ds[1].Code != "FL-W-OUTPUT-RUNNING-HEAD" ||
			ds[0].Span != d.Blocks[0].Span || ds[1].Span != d.Blocks[0].Span {
			t.Fatalf("%s diagnostics: %+v", format, ds)
		}
		body := render(t, format, d)
		if format == "epub" {
			z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
			if err != nil {
				t.Fatal(err)
			}
			body, err = fs.ReadFile(z, "EPUB/content.xhtml")
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, want := range []string{`class="running-head horizontal-tb"`, "text-align:center;", `class="preface"`, "<p>文</p>", `class="afterword"`} {
			if !bytes.Contains(body, []byte(want)) {
				t.Errorf("%s missing %q", format, want)
			}
		}
	}
	for _, format := range []string{"markdown", "txt"} {
		ds := writer.Diagnostics(format, d)
		if len(ds) != 4 || ds[3].Code != "FL-W-OUTPUT-ROLE" || ds[3].Span != d.Blocks[3].Span {
			t.Errorf("%s diagnostics: %+v", format, ds)
		}
	}
}

func TestEPUBCoverUsesExistingManifestItem(t *testing.T) {
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	d := sample()
	d.Blocks = nil
	for i, path := range []string{"illustration.png", "cover.png"} {
		r := document.Resource{ID: document.ResourceID(path), Path: path, MediaType: "image/png", Width: 3, Height: 2, Data: pngData.Bytes(), SHA256: fmt.Sprintf("%x", sha256.Sum256(pngData.Bytes()))}
		d.Resources = append(d.Resources, r)
		span := document.Span{Start: i, End: i + 1}
		in := document.Inline{Type: "image", ResourceID: r.ID, Text: "絵", Span: span}
		d.Blocks = append(d.Blocks, document.Block{Type: "image", Inlines: []document.Inline{in}, Span: span})
	}
	for _, role := range []string{"", "cover"} {
		d.Blocks[1].Role = role
		book := render(t, "epub", d)
		z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
		if err != nil {
			t.Fatal(err)
		}
		container, err := fs.ReadFile(z, "META-INF/container.xml")
		if err != nil {
			t.Fatal(err)
		}
		var index struct {
			Package struct {
				Path string `xml:"full-path,attr"`
			} `xml:"rootfiles>rootfile"`
		}
		if err := xml.Unmarshal(container, &index); err != nil {
			t.Fatal(err)
		}
		pkg, err := fs.ReadFile(z, index.Package.Path)
		if err != nil {
			t.Fatal(err)
		}
		var opf struct {
			Items []struct {
				Href       string `xml:"href,attr"`
				Properties string `xml:"properties,attr"`
			} `xml:"manifest>item"`
		}
		if err := xml.Unmarshal(pkg, &opf); err != nil {
			t.Fatal(err)
		}
		href := "images/" + d.Resources[1].ID + ".png"
		found := 0
		for _, item := range opf.Items {
			if item.Href == href {
				found++
			}
			if (item.Properties == "cover-image") != (role == "cover" && item.Href == href) {
				t.Errorf("role %q, unexpected cover property: %+v", role, item)
			}
		}
		if found != 1 {
			t.Errorf("role %q, got %d manifest entries for %s", role, found, href)
		}
	}
}
