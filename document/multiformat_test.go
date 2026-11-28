package document

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func nestedDocument() Document {
	s := Span{1, 20}
	p := Block{Type: "paragraph", Span: s, Inlines: []Inline{{Type: "link", Href: "note#p", Span: s, Children: []Inline{
		{Type: "strong", Span: Span{1, 7}, Children: []Inline{{Type: "code", Text: "A", Span: Span{3, 6}}}},
		{Type: "softbreak", Span: Span{7, 9}, Text: "\n"},
		{Type: "emphasis", Span: Span{9, 16}, Children: []Inline{{Type: "text", Text: "B", Span: Span{10, 11}}}},
	}}}}
	item := Block{Type: "item", Span: s, Children: []Block{p}}
	list := Block{Type: "list", Span: s, Ordered: true, Start: 3, Children: []Block{item}}
	return Document{SchemaVersion: SchemaVersion, Source: "text/book.md", Metadata: Metadata{Title: "庭", Language: "ja"},
		Blocks: []Block{{Type: "quote", Span: s, Children: []Block{list}},
			{Type: "rule", Span: Span{21, 24}},
			{Type: "code", Span: Span{30, 40}, Inlines: []Inline{{Type: "text", Text: "x", Span: Span{34, 35}}}},
			{Type: "heading", Level: 6, Span: Span{41, 52}, Inlines: []Inline{{Type: "text", Text: "h", Span: Span{47, 48}}}},
		}}
}

func TestMultiformatDocument(t *testing.T) {
	d := nestedDocument()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for b := range WalkBlocks(d.Blocks) {
		kinds = append(kinds, b.Type)
	}
	if !slices.Equal(kinds, []string{"quote", "list", "item", "paragraph", "rule", "code", "heading"}) {
		t.Fatal(kinds)
	}
	if label := d.Blocks[0].Children[0].Children[0].Children[0].Inlines[0].PlainText(); label != "A\nB" {
		t.Fatal(label)
	}
	nav := PlanNavigation(&d)
	if !d.Blocks[0].HasVisibleContent() || len(nav.TOC) != 1 || nav.TOC[0].Level != 6 {
		t.Fatal(nav)
	}
	for _, version := range []string{"0.1", "0.2", "0.3", "0.4"} {
		d.SchemaVersion = version
		d.Source = ""
		if !errors.Is(d.Validate(), ErrInvalid) {
			t.Fatal("new nodes accepted for", version)
		}
	}
}

func TestBlockSourceOrder(t *testing.T) {
	d := nestedDocument()
	d.Source = ""
	d.Blocks = []Block{{Type: "rule", Source: "a", Span: Span{0, 3}},
		{Type: "rule", Source: "b", Span: Span{0, 2}}, {Type: "rule", Source: "a", Span: Span{3, 7}}}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	d.Blocks[2].Span.Start--
	if !errors.Is(d.Validate(), ErrInvalid) {
		t.Fatal("overlapping spans in same source")
	}
}

func TestInvalidMultiformatNode(t *testing.T) {
	for name, change := range map[string]func(*Document){
		"source":                func(d *Document) { d.Source = "../x" },
		"child source":          func(d *Document) { d.Blocks[0].Children[0].Source = "other" },
		"outside parent":        func(d *Document) { d.Blocks[0].Children[0].Span.Start-- },
		"outside list":          func(d *Document) { d.Blocks[0] = d.Blocks[0].Children[0].Children[0] },
		"list child":            func(d *Document) { d.Blocks[0].Children[0].Children[0].Type = "quote" },
		"stray list attributes": func(d *Document) { d.Blocks[1].Ordered = true },
		"code shape":            func(d *Document) { d.Blocks[2].Inlines[0].Type = "unknown" },
		"forbidden href":        func(d *Document) { d.Blocks[3].Inlines[0].Href = "x" },
		"nested link": func(d *Document) {
			n := &d.Blocks[0].Children[0].Children[0].Children[0].Inlines[0].Children[0]
			n.Type, n.Href = "link", "note"
		},
		"cycle": func(d *Document) { d.Blocks[0].Children = d.Blocks[:1] },
	} {
		t.Run(name, func(t *testing.T) {
			d := nestedDocument()
			change(&d)
			if !errors.Is(d.Validate(), ErrInvalid) {
				t.Fatal("invalid IR accepted")
			}
		})
	}
}

func TestValidLink(t *testing.T) {
	for _, link := range []string{"https://example.org/p?q=a&b=c#f", "HTTP://example.org/", "#x", "./note", "pages/%E6%98%A5%20x.html", "?q=x"} {
		if !ValidLink(link) {
			t.Errorf("rejected %q", link)
		}
	}
	for _, link := range []string{"", "javascript:alert(1)", "data:text/html,x", "file:///tmp/a", "//example.com",
		"/local", "a/../b", "\\evil", "http:relative", "https://user@example.org", "h%74tp:evil", "%2f%2fevil", "%252f", "%", "%ff", "#a\nb"} {
		if ValidLink(link) {
			t.Errorf("accepted %q", link)
		}
	}
}

func FuzzMultiformatIR(f *testing.F) {
	data, err := json.Marshal(nestedDocument())
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Fuzz(func(t *testing.T, data []byte) {
		var d Document
		if json.Unmarshal(data, &d) != nil || d.Validate() != nil {
			return
		}
		PlanNavigation(&d)
		for b := range WalkBlocks(d.Blocks) {
			for _, n := range b.Inlines {
				n.PlainText()
			}
		}
	})
}

func TestArchivePageAndPendingResource(t *testing.T) {
	d := nestedDocument()
	entry := "pages/leaf.png"
	id := ResourceID(entry)
	s := Span{0, 3}
	d.Source = ""
	d.Blocks = []Block{
		{Type: "boundary", BreakKind: "page", Source: entry, Inlines: []Inline{}},
		{Type: "image", Source: entry, Span: s, Inlines: []Inline{{Type: "image", ResourceID: id, Span: s}}},
		{Type: "heading", Source: "text.md", Level: 2, Span: Span{0, 2}, Inlines: []Inline{}},
	}
	d.Resources = []Resource{{Path: entry, ID: id, Data: []byte("raw")}}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	d.Blocks[0].Source = ""
	if !errors.Is(d.Validate(), ErrInvalid) {
		t.Fatal("accepted synthetic page without source")
	}
	d.Blocks = []Block{}
	d.SchemaVersion = "0.4"
	if !errors.Is(d.Validate(), ErrInvalid) {
		t.Fatal("legacy descriptor accepted unresolved data")
	}
	d.SchemaVersion = SchemaVersion
	d.Resources[0].Data = make([]byte, MaxResourceBytes+1)
	if !errors.Is(d.Validate(), ErrInvalid) {
		t.Fatal("accepted oversized pending data")
	}
}

func TestGaijiDiagnosticSource(t *testing.T) {
	d := nestedDocument()
	s := Span{1, 6}
	d.Blocks = []Block{{Type: "quote", Source: "nested.md", Span: s, Children: []Block{
		{Type: "paragraph", Span: s, Inlines: []Inline{
			{Type: "gaiji", Span: Span{1, 2}, Gaiji: &Gaiji{Status: "resolved", Raw: "※", Value: "ᄀ", Provenance: "manuscript"}},
			{Type: "emphasis", Span: Span{2, 6}, Children: []Inline{{Type: "text", Span: Span{3, 5}, Text: "ᅡ"}}},
		}},
	}}}
	var detail *ValidationError
	if err := d.Validate(); !errors.As(err, &detail) || detail.Diagnostic.Source != "nested.md" {
		t.Fatalf("missing source: %v", err)
	}
	ds, err := d.PreserveSplitGaiji()
	if err != nil || len(ds) != 1 || ds[0].Source != "nested.md" || ds[0].Span != (Span{1, 2}) {
		t.Fatalf("%+v %v", ds, err)
	}
}
