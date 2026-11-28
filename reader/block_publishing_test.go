package reader

import (
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func TestPublishingBlocks(t *testing.T) {
	source := strings.Join([]string{
		"［＃ここから横組み］", "［＃ここから２字下げ］", "甲",
		"［＃ここから４字下げ］", "［＃地から３字上げ］乙", "［＃ここで字下げ終わり］", "［＃ここで横組み終わり］",
		"［＃改丁］", "［＃２字下げ］雨［＃「雨」は小見出し］", "［＃改段］",
		"［＃ここから地付き］", "丙", "［＃ここで地付き終わり］", "［＃改ページ］",
		"［＃ここから縦組み］", "［＃ここから地から９９字上げ］", "丁", "［＃ここで字上げ終わり］", "［＃ここで縦組み終わり］", "末",
	}, "\r\n")
	d, w, e := Read(context.Background(), strings.NewReader(source), "aozora")
	if e != nil || len(w) != 0 || len(d.Blocks) != 9 {
		t.Fatalf("%v %v %#v", e, w, d)
	}
	for index, want := range map[int]document.BlockLayout{0: {WritingMode: "horizontal", Indent: 2}, 1: {WritingMode: "horizontal", Indent: 4, Raise: 3, Align: "end"}, 3: {Indent: 2}, 5: {Align: "end"}, 7: {WritingMode: "vertical", Raise: 99, Align: "end"}} {
		b := d.Blocks[index]
		if b.Layout == nil || *b.Layout != want {
			t.Fatal(index, b)
		}
		if n := b.Inlines[0]; source[n.Span.Start:n.Span.End] != n.Text {
			t.Fatal(n)
		}
	}
	for i, kind := range map[int]string{2: "recto", 4: "column", 6: "page"} {
		if b := d.Blocks[i]; b.Type != "boundary" || b.BreakKind != kind || b.Layout != nil || breakKind(source[b.Span.Start:b.Span.End]) != kind {
			t.Fatal(b)
		}
	}
	if d.Blocks[3].Type != "heading" || d.Blocks[8].Layout != nil {
		t.Fatal(d.Blocks)
	}
}

func TestPublishingBlockRecovery(t *testing.T) {
	for _, source := range []string{
		"［＃改丁］\n甲", "甲\n［＃改段］", "甲\n［＃改段］\n \n［＃改ページ］\n乙",
		"［＃ここから２字下げ］\n甲", "甲\n［＃ここで横組み終わり］", "［＃ここから地付き］\n［＃ここで地付き終わり］",
		"［＃ここから２字下げ］\n［＃ここから横組み］\n甲\n［＃ここで字下げ終わり］\n乙\n［＃ここで横組み終わり］",
		"［＃１００字下げ］甲", "甲［＃改ページ］乙",
	} {
		d, w, e := Read(context.Background(), strings.NewReader(source), "aozora")
		if e != nil || len(w) != strings.Count(source, "［＃") {
			t.Fatal(source, w, e)
		}
		j := 0
		for _, b := range d.Blocks {
			if b.Type != "paragraph" || b.Layout != nil {
				t.Fatal(b)
			}
			for _, n := range b.Inlines {
				if n.Type == "unknown" {
					if n.Span != w[j].Span || n.Text != source[n.Span.Start:n.Span.End] {
						t.Fatal(n, w[j])
					}
					j++
				}
			}
		}
		if j != len(w) {
			t.Fatal(j, w)
		}
	}
}

func TestPublishingEncodedBoundary(t *testing.T) {
	// CP932 bytes for 甲, CRLF, the page marker, CRLF, 乙.
	src, err := hex.DecodeString("8d620d0a816d819489fc8379815b8357816e0d0a89b3")
	if err != nil {
		t.Fatal(err)
	}
	d, w, e := ReadEncoded(context.Background(), strings.NewReader(string(src)), "aozora", "cp932")
	if e != nil || len(w) != 0 || len(d.Blocks) != 3 || d.Blocks[1].BreakKind != "page" || d.Blocks[1].Span != (document.Span{Start: 4, End: 18}) {
		t.Fatal(d, w, e)
	}
}

func FuzzPublishingRead(f *testing.F) {
	for _, s := range []string{"［＃ここから地付き］\n甲\n［＃ここで地付き終わり］", "［＃ここから横組み］\n［＃ここから１字下げ］\n芽\n［＃ここで横組み終わり］", "雨\n［＃改ページ］\n港", "［＃地から２字上げ］小舟《こぶね》［＃「小舟」に傍点］", "［＃挿絵（img/sea.png）入る］", "※［＃字、U+0061］《えー》\u0301", "※［＃字、U+845B］《かずら》\U000e0100", "［＃縦中横］1［＃「1」は縦中横］［＃縦中横終わり］"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, w, e := Read(context.Background(), strings.NewReader(s), "aozora")
		if e != nil {
			if !errors.Is(e, document.ErrInvalid) {
				t.Fatal(e)
			}
			return
		}
		again, other, e := Read(context.Background(), strings.NewReader(s), "aozora")
		if e != nil || !reflect.DeepEqual(d, again) || !reflect.DeepEqual(w, other) {
			t.Fatal("unstable parse", e)
		}
		for _, b := range d.Blocks {
			if b.Span.End > len(s) {
				t.Fatal(b.Span)
			}
			if b.Type == "boundary" && breakKind(s[b.Span.Start:b.Span.End]) != b.BreakKind {
				t.Fatal(b)
			}
			for _, n := range b.Inlines {
				if n.Type == "unknown" && n.Text != s[n.Span.Start:n.Span.End] {
					t.Fatal(n)
				}
			}
		}
	})
}
