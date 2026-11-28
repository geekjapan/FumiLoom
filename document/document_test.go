package document

import (
	"errors"
	"testing"
)

func TestValidate(t *testing.T) {
	makeDoc := func() *Document {
		s := Span{Start: 3, End: 15}
		return &Document{SchemaVersion: SchemaVersion, Metadata: Metadata{Title: "光", Language: "en-US"}, Blocks: []Block{{Type: "heading", Span: s, Inlines: []Inline{{Type: "ruby", Text: "光", Reading: "ひかり", Span: s}}}}}
	}
	if err := makeDoc().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Document){
		"version":              func(d *Document) { d.SchemaVersion = "other" },
		"blank title":          func(d *Document) { d.Metadata.Title = "　" },
		"metadata control":     func(d *Document) { d.Metadata.Title = "a\x00" },
		"empty author":         func(d *Document) { d.Metadata.Authors = []string{" "} },
		"control in id":        func(d *Document) { d.Metadata.Identifier = "id\x00" },
		"heading level":        func(d *Document) { d.Blocks[0].Level = 7 },
		"paragraph level":      func(d *Document) { d.Blocks[0].Type = "paragraph"; d.Blocks[0].Level = 1 },
		"line break content":   func(d *Document) { d.Blocks[0].Inlines[0].Type = "break" },
		"legacy heading level": func(d *Document) { d.SchemaVersion = "0.1"; d.Blocks[0].Level = 2 },
		"language":             func(d *Document) { d.Metadata.Language = "en--US" },
		"invalid UTF-8":        func(d *Document) { d.Blocks[0].Inlines[0].Text = "\xff" },
		"invalid scalar":       func(d *Document) { d.Blocks[0].Inlines[0].Reading = "\ufffe" },
		"unknown block":        func(d *Document) { d.Blocks[0].Type = "table" },
		"null inlines":         func(d *Document) { d.Blocks[0].Inlines = nil },
		"empty heading":        func(d *Document) { d.SchemaVersion = "0.4"; d.Blocks[0].Inlines = []Inline{} },
		"outside block":        func(d *Document) { d.Blocks[0].Inlines[0].Span.Start = 0 },
		"overlapping blocks":   func(d *Document) { d.Blocks = append(d.Blocks, d.Blocks[0]) },
		"overlapping inlines":  func(d *Document) { b := &d.Blocks[0]; b.Inlines = append(b.Inlines, b.Inlines[0]) },
		"nonruby reading":      func(d *Document) { d.Blocks[0].Inlines[0].Type = "text" },
		"missing reading":      func(d *Document) { d.Blocks[0].Inlines[0].Reading = "" },
		"unknown type":         func(d *Document) { d.Blocks[0].Inlines[0].Type = "raw-html" },
	} {
		t.Run(name, func(t *testing.T) {
			d := makeDoc()
			mutate(d)
			if !errors.Is(d.Validate(), ErrInvalid) {
				t.Fatal("accepted invalid IR")
			}
		})
	}
}

func TestValidRune(t *testing.T) {
	for _, r := range []rune{'\t', '\n', '\r', 0x20, 0xd7ff, 0xe000, 0xfffd, 0x10000, 0x10ffff} {
		if !ValidRune(r) {
			t.Errorf("rejected %U", r)
		}
	}
	for _, r := range []rune{-1, 0, 0xb, 0x1f, 0xd800, 0xdfff, 0xfffe, 0xffff, 0x110000} {
		if ValidRune(r) {
			t.Errorf("accepted %U", r)
		}
	}
}
