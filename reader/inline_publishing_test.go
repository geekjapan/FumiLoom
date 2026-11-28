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
		if err != nil || len(ds) != strings.Count(input, "縦中横") {
			t.Fatalf("%s: %v %v", input, ds, err)
		}
		var notes int
		for _, n := range d.Blocks[0].Inlines {
			if n.Layout != nil && n.Layout.Combine {
				t.Fatal("split box", n)
			}
			if n.Text == "2" && strings.Contains(input, "太字") && (n.Layout == nil || !n.Layout.Bold) {
				t.Fatal("lost bold", n)
			}
			if n.Type == "unknown" {
				if n.Text != input[n.Span.Start:n.Span.End] || !strings.Contains(n.Text, "縦中横") || ds[notes].Span != n.Span || ds[notes].Severity != "warning" {
					t.Fatal(n, ds)
				}
				notes++
			}
		}
		if notes != len(ds) {
			t.Fatal(d.Blocks, ds)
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
