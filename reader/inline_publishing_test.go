package reader

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func TestInlinePublishingForms(t *testing.T) {
	input := "着07［＃「07」は縦中横］ ［＃横組み］［＃太字］｜霧《きり》［＃「霧」に傍点］［＃太字終わり］［＃横組み終わり］"
	d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
	if err != nil || len(ds) != 0 {
		t.Fatalf("read: %v %v", ds, err)
	}
	ns := d.Blocks[0].Inlines
	if len(ns) != 4 || ns[0].Text != "着" || ns[0].Layout != nil || ns[1].Text != "07" || !ns[1].Layout.Combine || ns[3].Reading != "きり" ||
		*ns[3].Layout != (document.InlineLayout{WritingMode: "horizontal", Bold: true, Emphasis: "dot"}) {
		t.Fatalf("%+v", ns)
	}
	for i, source := range []string{"着", "07", " ", "｜霧《きり》"} {
		if input[ns[i].Span.Start:ns[i].Span.End] != source {
			t.Fatalf("span %d = %+v", i, ns[i].Span)
		}
	}
}

func TestInlinePublishingEncodedSpan(t *testing.T) {
	raw, err := hex.DecodeString("92a98a43816d819481758a43817682c99654935f816e")
	if err != nil {
		t.Fatal(err)
	}
	for _, encoding := range []string{"cp932", "shift_jis"} {
		d, ds, err := ReadEncoded(context.Background(), bytes.NewReader(raw), "aozora", encoding)
		if err != nil || len(ds) != 0 {
			t.Fatalf("%s: %v %v", encoding, ds, err)
		}
		ns := d.Blocks[0].Inlines
		if len(ns) != 2 || ns[1].Text != "海" || ns[1].Span != (document.Span{Start: 2, End: 4}) || ns[1].Layout.Emphasis != "dot" {
			t.Fatal(ns)
		}
	}
}

func TestInlinePublishingAmbiguity(t *testing.T) {
	for _, input := range []string{
		"駅駅［＃「駅」は太字］", "駅［＃「空」は横組み］", "｜海辺《うみべ》［＃「辺」に傍点］",
		"［＃太字］駅", "駅［＃傍点終わり］", "［＃太字］［＃太字終わり］",
		"［＃太字］［＃傍点］駅［＃太字終わり］［＃傍点終わり］",
		"［＃太字］［＃太字］駅［＃太字終わり］［＃太字終わり］",
		"［＃図（x.png、横0×縦2）入る］",
	} {
		d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
		if err != nil || len(ds) != strings.Count(input, "［＃") {
			t.Fatalf("%s: %v %v", input, ds, err)
		}
		for _, n := range d.Blocks[0].Inlines {
			if n.Layout != nil || n.Type == "unknown" && n.Text != input[n.Span.Start:n.Span.End] {
				t.Fatal(n)
			}
		}
	}
}

func TestInlinePublishingImage(t *testing.T) {
	input := "線［＃経路図（img/map.png、横3×縦2）入る］上\n［＃別の説明（img/map.png）入る］"
	d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
	if err != nil || len(ds) != 0 {
		t.Fatalf("%v %v", ds, err)
	}
	if len(d.Resources) != 1 || d.Resources[0].ID != document.ResourceID("img/map.png") || d.Blocks[1].Type != "image" {
		t.Fatalf("%+v", d)
	}
	a, b := d.Blocks[0].Inlines[1], d.Blocks[1].Inlines[0]
	if a.ResourceID != b.ResourceID || a.Width != 3 || a.Height != 2 || a.Text != "経路図" || b.Text != "別の説明" || b.Width != 0 || b.Height != 0 {
		t.Fatalf("%+v %+v", a, b)
	}
	for _, path := range []string{"../map.png", "/map.png", "https://example.invalid/image.png", ""} {
		_, ds, err = Read(context.Background(), strings.NewReader("［＃図（"+path+"）入る］"), "aozora")
		if !errors.Is(err, document.ErrInvalid) || len(ds) == 0 || ds[len(ds)-1].Code != "invalid-resource-path" {
			t.Fatalf("%s: %v %v", path, ds, err)
		}
	}
}

func TestCombinedTextKeepsOneBox(t *testing.T) {
	for _, input := range []string{
		"［＃縦中横］1［＃太字］2［＃太字終わり］［＃縦中横終わり］",
		"［＃縦中横］12［＃「2」は太字］［＃縦中横終わり］",
		"1｜2《に》［＃「12」は縦中横］",
	} {
		d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
		if err != nil || len(ds) != 0 {
			t.Fatalf("%s: %v %v", input, ds, err)
		}
		ns := d.Blocks[0].Inlines
		if d.SchemaVersion != "0.4" || len(ns) != 1 || ns[0].Type != "group" || !ns[0].Layout.Combine || ns[0].Span != (document.Span{Start: 0, End: len(input)}) || len(ns[0].Children) != 2 || ns[0].PlainText() != "12" {
			t.Fatal(ns)
		}
		tail := ns[0].Children[1]
		if strings.Contains(input, "太字") && (tail.Layout == nil || !tail.Layout.Bold) || strings.Contains(input, "《に》") && tail.Reading != "に" {
			t.Fatal(tail)
		}
		var notes []string
		for _, m := range ns[0].Marks {
			notes = append(notes, input[m.Start:m.End])
		}
		if strings.Join(notes, "") != strings.Join(regexp.MustCompile("［＃[^］]+］").FindAllString(input, -1), "") {
			t.Fatal(notes)
		}

	}
	for _, input := range []string{"［＃縦中横］［＃太字］｜12《じゅうに》［＃太字終わり］［＃縦中横終わり］", "｜12《じゅうに》［＃「12」は縦中横］"} {
		d, ds, err := Read(context.Background(), strings.NewReader(input), "aozora")
		if err != nil || len(ds) != 0 {
			t.Fatal(ds, err)
		}
		ns := d.Blocks[0].Inlines
		if len(ns) != 1 || ns[0].Reading != "じゅうに" || ns[0].Layout == nil || !ns[0].Layout.Combine || ns[0].Layout.Bold != strings.Contains(input, "太字") {
			t.Fatal(ns)
		}
	}
}

func TestCompoundRubyBases(t *testing.T) {
	const star = "※［＃星、U+661F］"
	for _, tc := range []struct {
		input, prefix string
		childTypes    []string
	}{
		{"波の峰" + star + "川《ほし》", "波の", []string{"text", "gaiji", "text"}},
		{"波の\U0002EBF0" + star + "\U000323B0《ほし》", "波の", []string{"text", "gaiji", "text"}},
		{"波の峰" + star + "《ほし》", "波の", []string{"text", "gaiji"}},
		{"｜港" + star + "《ほし》", "", []string{"text", "gaiji"}},
		{"｜" + star + star + "《ほし》", "", []string{"gaiji", "gaiji"}},
		{"｜［＃太字］峰［＃太字終わり］港《ほし》", "", []string{"text", "text"}},
	} {
		d, ds, err := Read(t.Context(), strings.NewReader(tc.input), "aozora")
		if err != nil || len(ds) > 0 || d.SchemaVersion != "0.4" {
			t.Fatal(tc.input, err, ds)
		}
		ns := d.Blocks[0].Inlines
		n := ns[len(ns)-1]
		if n.Span != (document.Span{Start: len(tc.prefix), End: len(tc.input)}) || n.Type != "ruby" || n.Text != "" || n.Reading != "ほし" || len(n.Children) != len(tc.childTypes) {
			t.Fatal(tc.input, n)
		}
		var marks []string
		for _, m := range n.Marks {
			marks = append(marks, tc.input[m.Start:m.End])
		}
		expected := "《》"
		if strings.HasPrefix(tc.input, "｜") {
			expected = "｜《》"
		}
		if strings.Contains(tc.input, "太字") {
			expected = "｜［＃太字］［＃太字終わり］《》"
		}
		if strings.Join(marks, "") != expected {
			t.Fatal(marks)
		}
		for i, c := range n.Children {
			if c.Type != tc.childTypes[i] {
				t.Fatal(n.Children)
			}
		}
		if strings.Contains(tc.input, "太字") && !n.Children[0].Layout.Bold {
			t.Fatal(n.Children)
		}
	}
}

func TestGraphemeSafeAnnotations(t *testing.T) {
	for _, input := range []string{"｜［＃太字］e［＃太字終わり］《い》\u0301", "か｜［＃太字］\u3099［＃太字終わり］《が》", "か［＃太字］\u3099［＃太字終わり］", "か［＃「か」は太字］\u3099", "か\u3099［＃「\u3099」は太字］", "葛\U000e0100［＃「\U000e0100」は太字］", "👨‍👩［＃「👩」は太字］", "🇯🇵［＃「🇵」は太字］", "か｜\u3099《よみ》", "｜は《は》\u3099", "波《なみ》\u0301"} {
		d, ds, err := Read(t.Context(), strings.NewReader(input), "aozora")
		if err != nil || len(ds) == 0 {
			t.Fatal(input, err, ds)
		}
		for _, n := range d.Blocks[0].Inlines {
			if n.Type == "ruby" || n.Layout != nil {
				t.Fatal(input, n)
			}
		}
	}
	const input = "野の葛\U000e0100《かずら》｜か\u3099《が》"
	d, ds, err := Read(t.Context(), strings.NewReader(input), "aozora")
	if err != nil || len(ds) > 0 || d.SchemaVersion != "0.4" {
		t.Fatal(d, ds, err)
	}
	ns := d.Blocks[0].Inlines
	if len(ns) != 3 || ns[1].Text != "葛\U000e0100" || ns[2].Text != "か\u3099" {
		t.Fatal(ns)
	}
	for _, format := range []string{"plaintext", "aozora"} {
		input := "\ufeffX\U000e01ef川\U000e01ef"
		d, ds, err := Read(t.Context(), strings.NewReader(input), format)
		if err != nil || d.Blocks[0].Inlines[0].Text != input[3:] || len(ds) != 2 || ds[0].Code != "ivs-misplaced" || ds[1].Code != "ivs-unregistered" || input[ds[0].Span.Start:ds[0].Span.End] != "\U000e01ef" || input[ds[1].Span.Start:ds[1].Span.End] != "川\U000e01ef" {
			t.Fatal(format, d, ds, err)
		}
	}
}

func TestWarichuScopeAndCrossing(t *testing.T) {
	const source = "甲［＃割り注］前［＃改行］［＃縦中横］後［＃縦中横終わり］［＃割り注終わり］"
	d, ds, err := Read(t.Context(), strings.NewReader(source), "aozora")
	if err != nil || len(ds) > 0 {
		t.Fatal(ds, err)
	}
	w := d.Blocks[0].Inlines[1]
	if w.Type != "warichu" || len(w.Children) != 3 || w.Children[1].Type != "break" || source[w.Children[1].Span.Start:w.Children[1].Span.End] != "［＃改行］" || len(w.Marks) != 4 {
		t.Fatal(w)
	}
	const invalid = "［＃割り注］［＃太字］前［＃割り注終わり］後［＃太字終わり］"
	d, ds, err = Read(t.Context(), strings.NewReader(invalid), "aozora")
	if err != nil || len(ds) != 4 {
		t.Fatal(ds, err)
	}
	for _, n := range d.Blocks[0].Inlines {
		if n.Text != invalid[n.Span.Start:n.Span.End] || n.Layout != nil {
			t.Fatal(n)
		}
	}
}

func TestCompoundMarksLegacyBytes(t *testing.T) {
	// JIS X 0208 bracket, sharp and annotation characters, with single-byte digits.
	raw, err := hex.DecodeString("816d81948f63928689a1816e31816d819491be8e9a816e32816d819491be8e9a8f4982ed82e8816e816d81948f63928689a18f4982ed82e8816e")
	if err != nil {
		t.Fatal(err)
	}
	for _, enc := range []string{"cp932", "shift_jis"} {
		d, ds, err := ReadEncoded(t.Context(), bytes.NewReader(raw), "aozora", enc)
		if err != nil || len(ds) > 0 {
			t.Fatal(err, ds)
		}
		n := d.Blocks[0].Inlines[0]
		if !slices.Equal(n.Marks, []document.Span{{Start: 0, End: 12}, {Start: 13, End: 23}, {Start: 24, End: 40}, {Start: 40, End: 58}}) || n.Children[1].Span != (document.Span{Start: 23, End: 24}) {
			t.Fatal(n.Marks, n.Children)
		}
	}
}

func TestQuotedHeadingWithStyledRuby(t *testing.T) {
	const source = "｜［＃太字］峰［＃太字終わり］港《ほし》［＃「峰港」は大見出し］"
	d, ds, err := Read(t.Context(), strings.NewReader(source), "aozora")
	if err != nil || len(ds) > 0 || len(d.Blocks) != 1 {
		t.Fatal(ds, err)
	}
	toc := document.PlanNavigation(d).TOC
	if len(toc) != 1 || toc[0].Label != "峰港" {
		t.Fatal(toc)
	}
	b := d.Blocks[0]
	if b.Type != "heading" || b.Level != 1 || len(b.Inlines) != 1 || b.Inlines[0].PlainText() != "峰港" || b.Inlines[0].Reading != "ほし" || !b.Inlines[0].Children[0].Layout.Bold {
		t.Fatal(b)
	}
}

func TestWarichuBreakInsideCombinedText(t *testing.T) {
	const input = "札［＃割り注］前［＃縦中横］上［＃改行］下［＃縦中横終わり］後［＃割り注終わり］札"
	d, ds, err := Read(t.Context(), strings.NewReader(input), "aozora")
	if err != nil || len(ds) != 2 {
		t.Fatal(ds, err)
	}
	w := d.Blocks[0].Inlines[1]
	if w.Type != "warichu" || len(w.Children) != 7 || w.Children[3].Type != "break" {
		t.Fatal(w)
	}
	for i, index := range []int{1, 5} {
		note := w.Children[index]
		if note.Type != "unknown" || !strings.Contains(note.Text, "縦中横") || note.Text != input[note.Span.Start:note.Span.End] || ds[i].Code != "invalid-publishing-annotation" || ds[i].Span != note.Span {
			t.Fatal(note, ds)
		}
	}
}

func TestImplicitGaijiRubyKeepsSplitGraphemeLiteral(t *testing.T) {
	for _, tc := range []struct{ base, tail string }{
		{"※［＃字、U+0061］", "\u0301"},
		{"※［＃字、U+845B］", "\U000E0100"},
	} {
		const reading = "《えー》"
		d, ds, err := Read(t.Context(), strings.NewReader(tc.base+reading+tc.tail), "aozora")
		if err != nil || len(ds) == 0 || ds[0].Code != "malformed-ruby" {
			t.Fatal(tc, ds, err)
		}
		nodes := d.Blocks[0].Inlines
		if len(nodes) != 3 || nodes[0].Gaiji.Raw != tc.base || nodes[1].Type != "unknown" || nodes[1].Text != reading || nodes[1].Span != (document.Span{Start: len(tc.base), End: len(tc.base + reading)}) || ds[0].Span != nodes[1].Span || nodes[2].Text != tc.tail {
			t.Fatal(tc, nodes, ds)
		}
	}
}

func TestRangeAndReferenceDuplicate(t *testing.T) {
	for _, tc := range []struct{ name, prep string }{{"太字", "は"}, {"横組み", "は"}, {"傍点", "に"}, {"縦中横", "は"}} {
		note := "［＃「光」" + tc.prep + tc.name + "］"
		input := "［＃" + tc.name + "］光" + note + "［＃" + tc.name + "終わり］"
		d, ds, err := Read(t.Context(), strings.NewReader(input), "aozora")
		if err != nil || len(ds) != 1 || ds[0].Code != "invalid-publishing-annotation" || input[ds[0].Span.Start:ds[0].Span.End] != note {
			t.Fatal(tc, ds, err)
		}
		nodes := d.Blocks[0].Inlines
		if tc.name == "縦中横" {
			if nodes[0].Layout == nil || !nodes[0].Layout.Combine {
				t.Fatal(nodes)
			}
			nodes = nodes[0].Children
		} else if nodes[0].Layout == nil {
			t.Fatal(nodes)
		}
		if len(nodes) != 2 || nodes[1].Type != "unknown" || nodes[1].Text != note || nodes[1].Span != ds[0].Span {
			t.Fatal(tc, nodes)
		}
	}
}

func TestRepeatedReferencePositions(t *testing.T) {
	const unit = "沖岸［＃「岸」は太字］"
	input := strings.Repeat(unit, 256) + "｜尾《お》［＃不明］"
	d, ds, err := Read(t.Context(), strings.NewReader(input), "aozora")
	if err != nil || len(ds) != 1 || ds[0].Code != "unknown-annotation" || ds[0].Span.Start != strings.Index(input, "［＃不明］") {
		t.Fatalf("diagnostics=%v err=%v", ds, err)
	}
	ns := d.Blocks[0].Inlines
	if len(ns) != 514 || ns[512].Reading != "お" || ns[513].Text != "［＃不明］" {
		t.Fatalf("incorrect trailing inlines or count: %d", len(ns))
	}
	for i := 0; i < 256; i++ {
		begin := i * len(unit)
		head, tail := ns[2*i], ns[2*i+1]
		if head.Text != "沖" || head.Layout != nil || head.Span != (document.Span{Start: begin, End: begin + 3}) ||
			tail.Text != "岸" || tail.Layout == nil || !tail.Layout.Bold || tail.Span != (document.Span{Start: begin + 3, End: begin + 6}) {
			t.Fatalf("reference %d: %+v %+v", i, head, tail)
		}
	}
}
