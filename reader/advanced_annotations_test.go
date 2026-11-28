package reader

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func TestAdvancedAnnotations(t *testing.T) {
	input := "灯［＃割り注］夜渡［＃（ル）］［＃二］［＃改行］※［＃夜の鐘（glyphs/bell.png）入る］［＃割り注終わり］［＃割り注］空《そら》［＃割り注終わり］"
	d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
	if err != nil || len(ds) != 0 {
		t.Fatalf("read: %v, %v", err, ds)
	}
	ns := d.Blocks[0].Inlines
	if len(ns) != 3 || ns[1].Type != "warichu" || len(ns[1].Children) != 4 || ns[2].Type != "warichu" || len(ns[2].Children) != 1 || ns[2].Children[0].Reading != "そら" {
		t.Fatalf("warichu: %+v", ns)
	}
	raw := func(s document.Span) string { return input[s.Start:s.End] }
	c := ns[1].Children
	if len(ns[1].Marks) != 2 || raw(ns[1].Marks[0]) != "［＃割り注］" || raw(ns[1].Marks[1]) != "［＃割り注終わり］" || c[2].Type != "break" || raw(c[2].Span) != "［＃改行］" {
		t.Fatalf("warichu markers: %+v", ns[1])
	}
	k := c[1]
	if c[0].Text != "夜" || k.Type != "kanbun" || k.Text != "二" || k.Reading != "ル" || len(k.Children) != 1 || k.Children[0].Text != "渡" || len(k.Marks) != 2 || raw(k.Marks[0]) != "［＃（ル）］" || raw(k.Marks[1]) != "［＃二］" {
		t.Fatalf("kunten: %+v", c)
	}
	g := c[3]
	if len(d.Resources) != 1 || d.Resources[0].Path != "glyphs/bell.png" || g.Gaiji.Status != "image" || g.ResourceID != d.Resources[0].ID || g.Gaiji.Raw != raw(g.Span) || g.Gaiji.Description != "夜の鐘" {
		t.Fatalf("gaiji image: %+v %+v", g, d.Resources)
	}
}

func TestKuntenSourceBytes(t *testing.T) {
	// 山海［＃（ノ）］［＃一レ］ in the common Shift_JIS/CP932 repertoire.
	data, err := hex.DecodeString("8e528a43816d81948169836d816a816e816d819488ea838c816e")
	if err != nil {
		t.Fatal(err)
	}
	for _, encoding := range []string{"shift_jis", "cp932"} {
		d, ds, err := ReadEncoded(context.Background(), bytes.NewReader(data), "aozora", encoding)
		if err != nil || len(ds) != 0 {
			t.Fatalf("%s: %v %v", encoding, err, ds)
		}
		ns := d.Blocks[0].Inlines
		if len(ns) != 2 {
			t.Fatalf("%s: %+v", encoding, ns)
		}
		k := ns[1]
		if k.Type != "kanbun" || k.Children[0].Span != (document.Span{Start: 2, End: 4}) || len(k.Marks) != 2 || k.Marks[0] != (document.Span{Start: 4, End: 16}) || k.Marks[1] != (document.Span{Start: 16, End: 26}) || k.Span != (document.Span{Start: 2, End: 26}) {
			t.Fatalf("%s: %+v", encoding, k)
		}
	}
}

func TestKuntenGraphemeAndVerticalMark(t *testing.T) {
	for _, base := range []string{"山\U000E0100", "山‐", "山《やま》", "※［＃山の異体、U+20000］"} {
		input := "夜" + base + "［＃上レ］"
		d, _, err := Read(context.Background(), strings.NewReader(input), "aozora")
		if err != nil {
			t.Fatal(err)
		}
		ns := d.Blocks[0].Inlines
		k := ns[len(ns)-1]
		if k.Type != "kanbun" || k.Text != "上レ" || len(k.Children) != 1 || !strings.HasSuffix(input[k.Children[0].Span.Start:k.Children[0].Span.End], base) {
			t.Fatalf("%s: %+v", input, k)
		}
	}
}

func TestInvalidKuntenIsLiteral(t *testing.T) {
	for _, input := range []string{"［＃一］山", "山。［＃二］", "山［＃レ］［＃（ル）］", "山［＃（ル）］［＃（ノ）］", "山［＃一］［＃二］", "［＃割り注］山", "［＃改行］"} {
		d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
		if err != nil || len(ds) != strings.Count(input, "［＃") {
			t.Fatalf("%s: %v %v", input, err, ds)
		}
		var kept strings.Builder
		for _, n := range d.Blocks[0].Inlines {
			kept.WriteString(n.PlainText())
		}
		if kept.String() != input {
			t.Fatalf("%s reconstructed as %q", input, kept.String())
		}
	}
}

func TestGaijiImageResourceBoundary(t *testing.T) {
	_, ds, err := Read(context.Background(), strings.NewReader("｜※［＃図（../escape.png）入る］《ず》"), "aozora")
	if !errors.Is(err, document.ErrInvalid) || len(ds) != 1 || ds[0].Code != "invalid-resource-path" {
		t.Fatalf("%v %v", err, ds)
	}
	for _, input := range []string{"※［＃記号、U+2606］", "※［＃記号、第3水準1-84-01］"} {
		d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
		if err != nil || len(ds) != 0 {
			t.Fatalf("%s: %v %v", input, err, ds)
		}
		g := d.Blocks[0].Inlines[0].Gaiji
		if g == nil || g.Raw != input || g.Description != "記号" || g.Code == "" {
			t.Fatalf("%s: %+v", input, g)
		}
	}
}

func TestMalformedGaijiPreservesWholeNote(t *testing.T) {
	for _, raw := range []string{"※［＃U+7532、※［＃内側］］", "※［＃途中", "※［＃図（a.png、横0×縦3）入る］"} {
		d, ds, err := Read(context.Background(), strings.NewReader(raw), "aozora")
		if err != nil || len(ds) != 1 || ds[0].Span != (document.Span{Start: 0, End: len(raw)}) || len(d.Blocks[0].Inlines) != 1 || d.Blocks[0].Inlines[0].Type != "unknown" || d.Blocks[0].Inlines[0].Text != raw {
			t.Fatalf("%q: %v %v %+v", raw, err, ds, d)
		}
	}
}

func TestKuntenRubyBaseEligibility(t *testing.T) {
	for _, tc := range []struct {
		base     string
		eligible bool
	}{
		{"A海", true},
		{"［＃太字］海［＃太字終わり］A", true},
		{"※［＃U+20000］A", true},
		{"［＃太字］ABC［＃太字終わり］", false},
	} {
		input := "｜" + tc.base + "《海》［＃レ］"
		d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		nodes := d.Blocks[0].Inlines
		if tc.eligible {
			if len(ds) != 0 || len(nodes) != 1 || nodes[0].Type != "kanbun" || nodes[0].Children[0].Type != "ruby" || nodes[0].Text != "レ" {
				t.Fatalf("%s: %+v %v", input, nodes, ds)
			}
		} else if len(ds) != 1 || ds[0].Code != "invalid-publishing-annotation" || len(nodes) != 2 || nodes[0].Type != "ruby" || nodes[1].Type != "unknown" || nodes[1].Text != "［＃レ］" {
			t.Fatalf("%s: %+v %v", input, nodes, ds)
		}
	}
}

func TestKuntenUnicode17Ideographs(t *testing.T) {
	for _, glyph := range []string{"\U0002EBF0", "\U000323B0"} {
		for _, base := range []string{glyph, "｜A" + glyph + "《よみ》"} {
			input := base + "［＃（" + glyph + "）］［＃レ］"
			d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
			if err != nil || len(ds) != 0 {
				t.Fatalf("%s: %v %v", input, err, ds)
			}
			nodes := d.Blocks[0].Inlines
			if len(nodes) != 1 || nodes[0].Type != "kanbun" || nodes[0].Reading != glyph || nodes[0].Text != "レ" || len(nodes[0].Children) != 1 || nodes[0].Children[0].Span.End != len(base) {
				t.Fatalf("%s: %+v", input, nodes)
			}
		}
	}
}
