package document

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func advancedHeading() Document {
	s := Span{0, 18}
	nodes := []Inline{
		{Type: "ruby", Span: Span{1, 6}, Reading: "き", Children: []Inline{{Type: "text", Text: "木", Span: Span{2, 3}, Layout: &InlineLayout{Bold: true}}}},
		{Type: "kanbun", Span: Span{6, 10}, Reading: "ル", Text: "レ", Children: []Inline{{Type: "text", Text: "見", Span: Span{6, 7}}}, Marks: []Span{{7, 9}, {9, 10}}},
		{Type: "warichu", Span: Span{10, 14}, Children: []Inline{{Type: "text", Text: "朝", Span: Span{10, 11}}, {Type: "break", Text: "\n", Span: Span{11, 12}}, {Type: "text", Text: "夕", Span: Span{12, 13}}}},
		{Type: "gaiji", Span: Span{14, 17}, Gaiji: &Gaiji{Raw: "※", Code: "U+6728", Description: "木", Value: "木", Provenance: "manuscript", Status: "resolved"}},
	}
	return Document{SchemaVersion: SchemaVersion, Metadata: Metadata{Title: "庭", Language: "ja"}, Blocks: []Block{{Type: "heading", Span: s, Inlines: []Inline{{Type: "group", Span: s, Marks: []Span{{0, 1}, {17, 18}}, Layout: &InlineLayout{Combine: true}, Children: nodes}}}}}
}

func TestAdvancedHeading(t *testing.T) {
	d := advancedHeading()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	n := d.Blocks[0].Inlines[0]
	if got := n.PlainText(); got != "木見ルレ朝\n夕木" {
		t.Fatal(got)
	}
	if got := PlanNavigation(&d).TOC[0].Label; got != "木見ルレ朝 夕木" {
		t.Fatal(got)
	}
	if !d.Blocks[0].HasVisibleContent() {
		t.Fatal("empty heading")
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var copy Document
	if err = json.Unmarshal(raw, &copy); err != nil || !reflect.DeepEqual(d, copy) {
		t.Fatalf("roundtrip %v %s", err, raw)
	}
}

func TestAdvancedInvalid(t *testing.T) {
	for name, mutate := range map[string]func(*Inline){
		"child outside":            func(n *Inline) { n.Children[0].Span.Start = -1 },
		"child overlaps":           func(n *Inline) { n.Children[1].Span.Start = 5 },
		"empty group":              func(n *Inline) { n.Children = nil },
		"illegal mark":             func(n *Inline) { n.Marks[0].Start = -1 },
		"empty mark":               func(n *Inline) { n.Marks[1].End = 17 },
		"overlapping marks":        func(n *Inline) { n.Marks[1] = Span{0, 2} },
		"mark limit":               func(n *Inline) { n.Marks = make([]Span, MaxNodes+1) },
		"two ruby bases":           func(n *Inline) { n.Children[0].Text = "木" },
		"kanbun without notes":     func(n *Inline) { n.Children[1].Reading = ""; n.Children[1].Text = "" },
		"gaiji without provenance": func(n *Inline) { n.Children[3].Gaiji.Provenance = "" },
		"gaiji unsupported status": func(n *Inline) { n.Children[3].Gaiji.Status = "invented" },
		"unresolved with value":    func(n *Inline) { n.Children[3].Gaiji.Status = "unresolved" },
		"gaiji control":            func(n *Inline) { n.Children[3].Gaiji.Description = "\x00" },
		"text with gaiji":          func(n *Inline) { n.Children[3].Type = "text"; n.Children[3].Text = "木" },
		"image without reference":  func(n *Inline) { n.Children[3].Gaiji.Status = "image"; n.Children[3].Gaiji.Value = "" },
		"byte limit":               func(n *Inline) { n.Children[3].Gaiji.Raw = strings.Repeat("a", MaxBytes) },
		"node limit":               func(n *Inline) { n.Children = make([]Inline, MaxNodes) },
	} {
		t.Run(name, func(t *testing.T) {
			d := advancedHeading()
			mutate(&d.Blocks[0].Inlines[0])
			if !errors.Is(d.Validate(), ErrInvalid) {
				t.Fatal("accepted malformed IR")
			}
		})
	}
	for _, version := range []string{"0.1", "0.2", "0.3"} {
		d := advancedHeading()
		d.SchemaVersion = version
		if !errors.Is(d.Validate(), ErrInvalid) {
			t.Fatal("accepted compound in", version)
		}
	}
}

func TestGaijiPlainText(t *testing.T) {
	for _, status := range []string{"preserved", "unresolved", "invalid", "ambiguous", "image"} {
		d := advancedHeading()
		n := &d.Blocks[0].Inlines[0].Children[3]
		n.Gaiji.Status, n.Gaiji.Value = status, ""
		want := n.Gaiji.Raw
		if status == "image" {
			id := ResourceID("leaf.png")
			n.ResourceID = id
			d.Resources = []Resource{{ID: id, Path: "leaf.png"}}
			want = n.Gaiji.Description
		}
		if err := d.Validate(); err != nil {
			t.Fatal(status, err)
		}
		if got := n.PlainText(); got != want {
			t.Fatal(status, got)
		}
	}
}

func TestInlineDepth(t *testing.T) {
	d := advancedHeading()
	s := d.Blocks[0].Span
	n := Inline{Type: "text", Text: "奥", Span: s}
	for i := 1; i < MaxInlineDepth; i++ {
		n = Inline{Type: "group", Span: s, Children: []Inline{n}}
	}
	d.Blocks[0].Inlines = []Inline{n}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	d.Blocks[0].Inlines = []Inline{{Type: "group", Span: s, Children: []Inline{n}}}
	if !errors.Is(d.Validate(), ErrInvalid) {
		t.Fatal("accepted excessive depth")
	}
	d.Blocks[0].Inlines[0].Children = d.Blocks[0].Inlines
	if !errors.Is(d.Validate(), ErrInvalid) {
		t.Fatal("accepted cycle")
	}
}
