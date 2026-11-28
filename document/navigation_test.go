package document

import (
	"reflect"
	"testing"
)

func TestNavigation(t *testing.T) {
	heading := func(level int) Block {
		return Block{Type: "heading", Level: level, Inlines: []Inline{{Type: "ruby", Text: "灯", Reading: "あかり"}, {Type: "break", Text: "\n"}, {Type: "text", Text: "<&>"}}}
	}
	body := Block{Type: "paragraph", Inlines: []Inline{{Type: "text", Text: "序文"}}}
	boundary := Block{Type: "boundary", BreakKind: "page"}
	tests := []struct {
		name     string
		blocks   []Block
		chapters []Chapter
	}{
		{"empty", []Block{}, []Chapter{{0, 0}}},
		{"no headings", []Block{body, boundary}, []Chapter{{0, 2}}},
		{"consecutive boundaries", []Block{boundary, boundary, heading(1), boundary}, []Chapter{{0, 4}}},
		{"leading ASCII and ideographic spaces", []Block{{Type: "paragraph", Inlines: []Inline{{Type: "text", Text: "  \t　"}}}, heading(1)}, []Chapter{{0, 2}}},
		{"only minor headings", []Block{heading(3), heading(2)}, []Chapter{{0, 2}}},
		{"preface and consecutive majors", []Block{body, heading(1), heading(1)}, []Chapter{{0, 1}, {1, 2}, {2, 3}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := &Document{SchemaVersion: "0.3", Blocks: tc.blocks}
			got := PlanNavigation(d)
			if !reflect.DeepEqual(got.Chapters, tc.chapters) {
				t.Fatalf("chapters = %+v", got.Chapters)
			}
			for _, version := range []string{"0.1", "0.2"} {
				d.SchemaVersion = version
				got = PlanNavigation(d)
				if len(got.TOC) != 0 || !reflect.DeepEqual(got.Chapters, []Chapter{{0, len(tc.blocks)}}) {
					t.Fatalf("legacy plan = %+v", got)
				}
			}
		})
	}
	d := &Document{SchemaVersion: "0.3", Blocks: []Block{body, heading(1), heading(3), heading(3), heading(2), heading(3), heading(1)}}
	got := PlanNavigation(d)
	if len(got.TOC) != 2 || len(got.TOC[0].Children) != 3 || len(got.TOC[0].Children[2].Children) != 1 {
		t.Fatalf("incorrect nesting %+v", got.TOC)
	}
	last := got.TOC[1]
	if last.Level != 1 || last.Block != 6 || last.Chapter != 2 || last.Label != "灯 <&>" || last.Anchor != "heading-6" || got.Anchors[6] != last.Anchor {
		t.Fatalf("duplicate/ruby heading = %+v", last)
	}
}
