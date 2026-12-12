package reader

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func TestWebNovelBlocks(t *testing.T) {
	source := strings.Join([]string{
		"［＃区切り線］", "［＃改ページ］",
		"［＃ページの左右中央］", "［＃ここから柱］星の便り［＃ここで柱終わり］",
		"［＃３字下げ］［＃大見出し］第一章［＃大見出し終わり］",
		"［＃３字下げ］［＃中見出し］第一話［＃中見出し終わり］",
		"［＃ここから前書き］", "一行目。", "二行目。", "［＃ここで前書き終わり］",
		"｜港《みなと》に船が着いた。［＃ここから後書き］", "続く。", "［＃ここで後書き終わり］",
	}, "\r\n")
	plain, ds, err := Read(t.Context(), strings.NewReader(source), "aozora")
	if err != nil || len(ds) != 8 || plain.Blocks[0].Type != "paragraph" || plain.SchemaVersion != "0.3" {
		t.Fatal(plain, ds, err)
	}
	d, ds, err := ReadWebNovel(t.Context(), strings.NewReader(source), "utf-8")
	if err != nil || len(ds) != 0 || d.SchemaVersion != "0.5" || len(d.Blocks) != 9 {
		t.Fatal(d, ds, err)
	}
	b := d.Blocks
	if b[0].Type != "rule" || b[1].BreakKind != "page" || b[2].Role != "running-head" || b[2].Layout.Align != "center" || b[2].Inlines[0].Text != "星の便り" {
		t.Fatal(b[:3])
	}
	for i, heading := range b[3:5] {
		if heading.Level != i+1 || heading.Layout.Indent != 3 {
			t.Fatal(heading)
		}
	}
	if b[5].Role != "preface" || b[6].Role != "preface" || b[7].Role != "" || b[8].Role != "afterword" || b[7].Inlines[0].Reading != "みなと" {
		t.Fatal(b[5:])
	}
	for i, want := range map[int]string{
		2: "［＃ページの左右中央］\r\n［＃ここから柱］星の便り［＃ここで柱終わり］",
		5: "［＃ここから前書き］\r\n一行目。", 6: "二行目。\r\n［＃ここで前書き終わり］",
		7: "｜港《みなと》に船が着いた。", 8: "［＃ここから後書き］\r\n続く。\r\n［＃ここで後書き終わり］",
	} {
		if got := source[b[i].Span.Start:b[i].Span.End]; got != want {
			t.Errorf("block %d: got %q, want %q", i, got, want)
		}
	}
}

func TestWebNovelCP932(t *testing.T) {
	// 終。［＃ここから後書き］ CRLF 春。 CRLF ［＃ここで後書き終わり］
	raw, err := hex.DecodeString("8f498142816d819482b182b182a982e78ce38f9182ab816e0d0a8f7481420d0a816d819482b182b182c58ce38f9182ab8f4982ed82e8816e")
	if err != nil {
		t.Fatal(err)
	}
	d, ds, err := ReadWebNovel(t.Context(), bytes.NewReader(raw), "cp932")
	if err != nil || len(ds) != 0 || len(d.Blocks) != 2 {
		t.Fatal(d, ds, err)
	}
	body, end := d.Blocks[0], d.Blocks[1]
	if body.Span != (document.Span{Start: 0, End: 4}) || body.Inlines[0].Text != "終。" || end.Role != "afterword" ||
		end.Span != (document.Span{Start: 4, End: 56}) || end.Inlines[0].Span != (document.Span{Start: 26, End: 30}) {
		t.Fatal(d.Blocks)
	}
}

func TestWebNovelUnbalanced(t *testing.T) {
	for _, source := range []string{
		"［＃ページの左右中央］",
		"［＃ここから前書き］\n　\n［＃ここで前書き終わり］",
		"［＃ここから柱］［＃ここから柱］本文［＃ここで柱終わり］［＃ここで柱終わり］",
		"［＃ここから柱］［＃ここで柱終わり］",
		"本文末［＃ここから後書き］\n続き",
		"［＃ここから前書き］\n［＃ここで前書き終わり］",
		"［＃ここから前書き］\n一\n［＃ここで後書き終わり］",
		"［＃ここから前書き］\n一\n［＃ここから後書き］\n二\n［＃ここで後書き終わり］\n［＃ここで前書き終わり］",
	} {
		d, ds, err := ReadWebNovel(t.Context(), strings.NewReader(source), "")
		if err != nil || len(ds) != strings.Count(source, "［＃") {
			t.Fatal(source, ds, err)
		}
		var lines []string
		for _, b := range d.Blocks {
			if b.Role != "" {
				t.Fatal(b)
			}
			var line strings.Builder
			for _, n := range b.Inlines {
				line.WriteString(n.Text)
			}
			lines = append(lines, line.String())
		}
		if strings.Join(lines, "\n") != source {
			t.Fatal(lines)
		}
		for _, diag := range ds {
			if diag.Code != "unknown-annotation" || !strings.HasPrefix(source[diag.Span.Start:diag.Span.End], "［＃") {
				t.Fatal(diag)
			}
		}
	}
}

func TestWebNovelCover(t *testing.T) {
	const first = "［＃表紙（星.png）入る］"
	const another = "［＃表紙（別.png）入る］"
	source := first + "\n［＃挿絵（星.png）入る］\n" + another
	d, ds, err := ReadWebNovel(t.Context(), strings.NewReader(source), "")
	if err != nil || len(ds) != 1 || ds[0].Code != "invalid-publishing-annotation" || len(d.Resources) != 1 || len(d.Blocks) != 3 {
		t.Fatal(d, ds, err)
	}
	a, b, c := d.Blocks[0], d.Blocks[1], d.Blocks[2]
	if a.Role != "cover" || a.Type != "image" || b.Role != "" || b.Type != "image" || a.Inlines[0].ResourceID != b.Inlines[0].ResourceID ||
		c.Inlines[0].Type != "unknown" || c.Inlines[0].Text != another || ds[0].Span != c.Span {
		t.Fatal(d.Blocks, ds)
	}
	old, ds, err := Read(t.Context(), strings.NewReader(first), "aozora")
	if err != nil || len(ds) != 0 || old.Blocks[0].Role != "" || old.Blocks[0].Type != "image" {
		t.Fatal(old, ds, err)
	}
}

func TestWebNovelSectionAlignment(t *testing.T) {
	const source = "［＃ここから前書き］\n［＃ページの左右中央］\n序文\n［＃ここで前書き終わり］"
	d, ds, err := ReadWebNovel(t.Context(), strings.NewReader(source), "")
	if err != nil || len(ds) != 0 || len(d.Blocks) != 1 {
		t.Fatal(d, ds, err)
	}
	b := d.Blocks[0]
	if b.Role != "preface" || b.Layout == nil || b.Layout.Align != "center" || b.Span != (document.Span{End: len(source)}) {
		t.Fatal(b)
	}
}

func TestWebNovelWarningsBeforeError(t *testing.T) {
	const prefix = "［＃区切り線］\n［＃ここから前書き］\n序文\n［＃ここで前書き終わり］\n"
	const source = prefix + "［＃表紙（../a.png）入る］"
	_, ds, err := ReadWebNovel(t.Context(), strings.NewReader(source), "")
	if err == nil || len(ds) != 1 || ds[0].Code != "invalid-resource-path" || ds[0].Span != (document.Span{Start: len(prefix), End: len(source)}) {
		t.Fatal(ds, err)
	}
}
