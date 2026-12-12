package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func publication() Document {
	p := "写真/あさ.png"
	s := Span{0, 12}
	return Document{
		SchemaVersion: SchemaVersion, WritingMode: "vertical", Metadata: Metadata{Title: "朝", Language: "ja"},
		Resources: []Resource{{ID: ResourceID(p), Path: p}},
		Blocks: []Block{
			{Type: "image", Span: s, Layout: &BlockLayout{Indent: 2, Align: "end"}, Inlines: []Inline{{Type: "image", Span: s, Text: "朝の空", Width: 12, Height: 8, ResourceID: ResourceID(p)}}},
			{Type: "boundary", BreakKind: "recto", Span: Span{12, 24}, Inlines: []Inline{}},
			{Type: "paragraph", Span: Span{24, 30}, Inlines: []Inline{{Type: "ruby", Span: Span{24, 30}, Text: "朝", Reading: "あさ", Layout: &InlineLayout{Emphasis: "dot", WritingMode: "horizontal", Bold: true}}}},
		},
	}
}

func TestPublicationValidation(t *testing.T) {
	d := publication()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Document){
		"legacy features": func(d *Document) { d.SchemaVersion = "0.2" },
		"legacy layout": func(d *Document) {
			d.SchemaVersion = "0.2"
			d.Blocks = d.Blocks[2:]
			d.WritingMode = ""
			d.Resources = nil
		},
		"invalid writing mode":   func(d *Document) { d.WritingMode = "sideways" },
		"invalid block mode":     func(d *Document) { d.Blocks[0].Layout.WritingMode = "vertical-rl" },
		"invalid align":          func(d *Document) { d.Blocks[0].Layout.Align = "left" },
		"indent outside bounds":  func(d *Document) { d.Blocks[0].Layout.Indent = 100 },
		"negative raise":         func(d *Document) { d.Blocks[0].Layout.Raise = -1 },
		"empty image block":      func(d *Document) { d.Blocks[0].Inlines = []Inline{} },
		"unregistered image":     func(d *Document) { d.Resources = nil },
		"duplicate descriptor":   func(d *Document) { d.Resources = append(d.Resources, d.Resources[0]) },
		"forged resource ID":     func(d *Document) { d.Resources[0].ID = "img-../x" },
		"resource count":         func(d *Document) { d.Resources = make([]Resource, MaxResources+1) },
		"invalid dimension pair": func(d *Document) { d.Blocks[0].Inlines[0].Height = 0 },
		"pixel budget": func(d *Document) {
			n := &d.Blocks[0].Inlines[0]
			n.Width, n.Height = MaxImageDimension, MaxImageDimension
		},
		"image fields on text":  func(d *Document) { d.Blocks[2].Inlines[0].Width = 10 },
		"incomplete descriptor": func(d *Document) { d.Resources[0].Width = 10 },
		"hash mismatch": func(d *Document) {
			r := &d.Resources[0]
			r.Width, r.Height, r.Data, r.SHA256, r.MediaType = 1, 1, []byte("a"), strings.Repeat("0", 64), "image/png"
		},
		"unknown boundary":        func(d *Document) { d.Blocks[1].BreakKind = "line" },
		"zero-width boundary":     func(d *Document) { d.Blocks[1].Span.End = d.Blocks[1].Span.Start },
		"layout on boundary":      func(d *Document) { d.Blocks[1].Layout = &BlockLayout{} },
		"break kind on paragraph": func(d *Document) { d.Blocks[2].BreakKind = "page" },
		"unknown emphasis":        func(d *Document) { d.Blocks[2].Inlines[0].Layout.Emphasis = "css" },
	} {
		t.Run(name, func(t *testing.T) {
			d := publication()
			mutate(&d)
			if !errors.Is(d.Validate(), ErrInvalid) {
				t.Fatal("accepted invalid IR")
			}
		})
	}
	for _, version := range []string{"0.1", "0.2", "0.3"} {
		d := publication()
		d.SchemaVersion, d.WritingMode, d.Resources, d.Blocks = version, "", nil, d.Blocks[2:]
		d.Blocks[0].Inlines[0].Layout = nil
		if err := d.Validate(); err != nil {
			t.Errorf("schema %s: %v", version, err)
		}
	}
}

func TestResourcePath(t *testing.T) {
	for _, path := range []string{"", "/abs", "../p", "a/../p", "./p", "a//p", "a/", "https://host/a", "x%2fy", "foo#x", "a?b", "C:/x", `a\b`, ". ", "p.", "nul.txt", "nul .txt", "COM¹.png", "LPT9", "foo/CONIN$/bar", "CONOUT$", "a\n.jpg", "a\u007f.jpg", "x\xff", "foo|bar", strings.Repeat("x", 256)} {
		if !errors.Is(ValidateResourcePath(path), ErrInvalid) {
			t.Errorf("accepted %q", path)
		}
	}
	for _, path := range []string{"p.png", "写真/空と海.jpg", "my pictures/a.b.png", "company/x.png"} {
		if err := ValidateResourcePath(path); err != nil {
			t.Errorf("%q: %v", path, err)
		}
	}
}

func TestResourceJSON(t *testing.T) {
	d := publication()
	r := &d.Resources[0]
	r.Data = []byte("private resource content")
	r.SHA256 = fmt.Sprintf("%x", sha256.Sum256(r.Data))
	r.Width, r.Height, r.MediaType = 7, 2, "image/png"
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("cHJpdmF0")) {
		t.Fatal("resource bytes in JSON")
	}
	var parsed Document
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if err := parsed.Validate(); err != nil {
		t.Fatal(err)
	}
	if out := parsed.Resources[0]; out.Data != nil || out.ID != r.ID || out.SHA256 != r.SHA256 || out.Width != r.Width || out.Height != r.Height {
		t.Fatalf("parsed descriptor %+v", out)
	}
}

func FuzzDocument(f *testing.F) {
	advanced, err := json.Marshal(advancedHeading())
	if err != nil {
		f.Fatal(err)
	}
	f.Add(advanced)
	d := publication()
	data, _ := json.Marshal(d)
	f.Add(data)
	d.Blocks[0].Inlines[0].ResourceID = "../x"
	data, _ = json.Marshal(d)
	f.Add(data)
	f.Add([]byte(`{"schemaVersion":"0.1","metadata":{"title":"夜","language":"ja"},"blocks":[]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var d Document
		if err := json.Unmarshal(data, &d); err != nil {
			return
		}
		if err := d.Validate(); err != nil {
			if !errors.Is(err, ErrInvalid) {
				t.Fatal(err)
			}
			return
		}
		out, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		var roundTrip Document
		if err := json.Unmarshal(out, &roundTrip); err != nil {
			t.Fatal(err)
		}
		if err := roundTrip.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestWebNovelBlocks(t *testing.T) {
	d := publication()
	d.Blocks[0].Role = "cover"
	d.Blocks[2].Role = "running-head"
	d.Blocks[2].Layout = &BlockLayout{Align: "center"}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Document){
		"unknown role":    func(d *Document) { d.Blocks[2].Role = "style" },
		"cover paragraph": func(d *Document) { d.Blocks[2].Role = "cover" },
		"preface image":   func(d *Document) { d.Blocks[0].Role = "preface" },
		"old role":        func(d *Document) { d.SchemaVersion = "0.4" },
		"old center": func(d *Document) {
			d.SchemaVersion = "0.4"
			d.Blocks[0].Role, d.Blocks[2].Role = "", ""
		},
		"duplicate cover": func(d *Document) {
			second := d.Blocks[0]
			second.Span = Span{30, 42}
			second.Inlines = []Inline{second.Inlines[0]}
			second.Inlines[0].Span = second.Span
			d.Blocks = append(d.Blocks, second)
		},
		"nested cover": func(d *Document) {
			d.Blocks = []Block{{Type: "quote", Children: d.Blocks, Span: Span{0, 30}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			book := d
			book.Blocks = append([]Block(nil), d.Blocks...)
			mutate(&book)
			if !errors.Is(book.Validate(), ErrInvalid) {
				t.Fatal("accepted invalid role or alignment")
			}
		})
	}
}
