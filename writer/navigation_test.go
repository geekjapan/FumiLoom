package writer_test

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io/fs"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func TestNavigationLinksAndSpine(t *testing.T) {
	d := sample()
	d.WritingMode = "vertical"
	d.Blocks = nil
	for i, level := range []int{0, 1, 3, 2, 1} {
		typ := "heading"
		if level == 0 {
			typ = "paragraph"
		}
		span := document.Span{Start: i, End: i + 1}
		d.Blocks = append(d.Blocks, document.Block{Type: typ, Level: level, Span: span, Inlines: []document.Inline{{Type: "text", Text: "<&>", Span: span}}})
	}
	book := render(t, "epub", d)
	z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) []byte {
		body, err := fs.ReadFile(z, "EPUB/"+path)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	var pkg struct {
		Items []struct {
			ID   string `xml:"id,attr"`
			Href string `xml:"href,attr"`
		} `xml:"manifest>item"`
		Spine struct {
			Progression string `xml:"page-progression-direction,attr"`
			Refs        []struct {
				ID string `xml:"idref,attr"`
			} `xml:"itemref"`
		} `xml:"spine"`
	}
	if err := xml.Unmarshal(read("book.opf"), &pkg); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]string{}
	for _, item := range pkg.Items {
		read(item.Href)
		manifest[item.ID] = item.Href
	}
	names := []string{"content.xhtml", "chapter-2.xhtml", "chapter-3.xhtml"}
	if len(pkg.Spine.Refs) != len(names) || pkg.Spine.Progression != "rtl" {
		t.Fatalf("spine %+v", pkg.Spine)
	}
	for i, ref := range pkg.Spine.Refs {
		if manifest[ref.ID] != names[i] {
			t.Fatalf("spine %d %s", i, manifest[ref.ID])
		}
	}
	nav := read("nav.xhtml")
	html := render(t, "html", d)
	for i, href := range []string{"chapter-2.xhtml#heading-1", "chapter-2.xhtml#heading-2", "chapter-2.xhtml#heading-3", "chapter-3.xhtml#heading-4"} {
		path, fragment, _ := strings.Cut(href, "#")
		if !bytes.Contains(nav, []byte(`href="`+href+`">&lt;&amp;&gt;</a>`)) || !bytes.Contains(html, []byte(`href="#`+fragment+`">&lt;&amp;&gt;</a>`)) {
			t.Fatalf("escaped TOC label or href missing %q", href)
		}
		id := []byte(`id="` + fragment + `"`)
		if bytes.Count(html, id) != 1 || bytes.Count(read(path), id) != 1 {
			t.Fatalf("missing or duplicate anchor %d", i)
		}
	}
}

func TestCrossChapterRecto(t *testing.T) {
	d := sample()
	d.Blocks = nil
	// Empty paragraphs carry a recto boundary forward. Intervening text consumes it.
	for i, kind := range []string{"heading", "recto", "empty", "empty", "heading", "recto", "paragraph", "heading"} {
		span := document.Span{Start: i, End: i + 1}
		block := document.Block{Type: kind, Span: span, Inlines: []document.Inline{}}
		switch kind {
		case "recto":
			block.Type, block.BreakKind = "boundary", "recto"
		case "empty":
			block.Type = "paragraph"
		default:
			block.Inlines = append(block.Inlines, document.Inline{Type: "text", Text: "文", Span: span})
		}
		d.Blocks = append(d.Blocks, block)
	}
	for _, tc := range []struct{ mode, side string }{{"horizontal", "right"}, {"vertical", "left"}} {
		t.Run(tc.mode, func(t *testing.T) {
			d.WritingMode = tc.mode
			book := render(t, "epub", d)
			z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
			if err != nil {
				t.Fatal(err)
			}
			read := func(name string) []byte {
				body, err := fs.ReadFile(z, "EPUB/"+name)
				if err != nil {
					t.Fatal(err)
				}
				return body
			}
			var pkg struct {
				Items []struct {
					Side string `xml:"properties,attr"`
				} `xml:"spine>itemref"`
			}
			if err := xml.Unmarshal(read("book.opf"), &pkg); err != nil {
				t.Fatal(err)
			}
			if len(pkg.Items) != 3 || pkg.Items[0].Side != "" || pkg.Items[1].Side != "page-spread-"+tc.side || pkg.Items[2].Side != "" {
				t.Fatalf("spine = %+v", pkg.Items)
			}
			for i, name := range []string{"content.xhtml", "chapter-2.xhtml"} {
				var chapter struct {
					Div struct {
						Class  string `xml:"class,attr"`
						Hidden string `xml:"hidden,attr"`
					} `xml:"body>div"`
				}
				if err := xml.Unmarshal(read(name), &chapter); err != nil {
					t.Fatal(err)
				}
				if chapter.Div.Class != "break-recto" || (chapter.Div.Hidden == "hidden") != (i == 0) {
					t.Fatalf("%s marker %+v", name, chapter.Div)
				}
			}
		})
	}
}

func TestDefaultIdentifierSeparatesTitleAndCreators(t *testing.T) {
	d := sample()
	d.Metadata.Identifier = ""
	seen := map[string]bool{}
	for _, tc := range []struct {
		title   string
		authors []string
	}{
		{"灯", []string{"甲", "乙丙"}},
		{"灯", []string{"甲乙", "丙"}},
		{"灯", []string{"乙丙", "甲"}},
		{"灯", []string{"甲乙丙"}},
		{"灯甲", []string{"乙丙"}},
		{"星", []string{"甲", "乙丙"}},
	} {
		d.Metadata.Title, d.Metadata.Authors = tc.title, tc.authors
		book := render(t, "epub", d)
		z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
		if err != nil {
			t.Fatal(err)
		}
		data, err := fs.ReadFile(z, "EPUB/book.opf")
		if err != nil {
			t.Fatal(err)
		}
		var pkg struct {
			Identifier string `xml:"metadata>identifier"`
		}
		if err := xml.Unmarshal(data, &pkg); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(pkg.Identifier, "sha256:") || seen[pkg.Identifier] {
			t.Fatalf("title %q authors %v gave missing or repeated identifier %q", tc.title, tc.authors, pkg.Identifier)
		}
		seen[pkg.Identifier] = true
	}
}
