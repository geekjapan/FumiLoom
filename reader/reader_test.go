package reader

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/geekjapan/FumiLoom/document"
)

func TestSourceSpans(t *testing.T) {
	src := "\ufeff［＃中見出し］雲の庭［＃中見出し終わり］\r\n\r｜芽《め》を［＃星形］\n"
	d, w, err := Read(context.Background(), iotest.OneByteReader(strings.NewReader(src)), "aozora")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Blocks) != 3 || d.Blocks[0].Type != "heading" || len(d.Blocks[1].Inlines) != 0 {
		t.Fatal(d.Blocks)
	}
	literal := func(s document.Span) string { return src[s.Start:s.End] }
	if d.Blocks[0].Span.Start != 3 || literal(d.Blocks[0].Inlines[0].Span) != "雲の庭" || literal(d.Blocks[1].Span) != "" {
		t.Fatal(d.Blocks[:2])
	}
	nodes := d.Blocks[2].Inlines
	if len(nodes) != 3 || nodes[0].Type != "ruby" || nodes[0].Text != "芽" || nodes[0].Reading != "め" || literal(nodes[0].Span) != "｜芽《め》" || nodes[1].Text != "を" || nodes[2].Text != "［＃星形］" {
		t.Fatal(nodes)
	}
	if len(w) != 1 || w[0].Severity != "warning" || w[0].Code != "unknown-annotation" || w[0].Span != nodes[2].Span {
		t.Fatal(w)
	}
	d, w, err = Read(context.Background(), strings.NewReader(src), "plaintext")
	if err != nil || len(w) != 0 || d.Blocks[0].Type != "paragraph" || d.Blocks[2].Inlines[0].Text != "｜芽《め》を［＃星形］" {
		t.Fatal(d, w, err)
	}
}

func TestRecovery(t *testing.T) {
	for _, src := range []string{"｜《よみ》", "｜木《》", "｜木《よ", "｜木｜枝《えだ》", "｜草《く《さ》》", "葉《は》", "［＃とじない", "［＃中見出し］［＃中見出し終わり］", "［＃中見出し］一［＃中見出し終わり］二［＃中見出し終わり］"} {
		d, w, err := Read(context.Background(), strings.NewReader(src), "aozora")
		if err != nil || len(w) == 0 || d.Blocks[0].Type != "paragraph" {
			t.Fatalf("%q: %v %v", src, w, err)
		}
		var rebuilt strings.Builder
		for _, n := range d.Blocks[0].Inlines {
			if n.Type == "ruby" {
				rebuilt.WriteString("｜" + n.Text + "《" + n.Reading + "》")
			} else {
				rebuilt.WriteString(n.Text)
			}
			if n.Type == "unknown" && src[n.Span.Start:n.Span.End] != n.Text {
				t.Fatal(n)
			}
		}
		if rebuilt.String() != src {
			t.Fatal(src, rebuilt.String())
		}
	}
}

func TestReadBoundaries(t *testing.T) {
	for _, src := range []string{"", "\ufeff"} {
		d, w, err := Read(context.Background(), strings.NewReader(src), "aozora")
		if err != nil || d.Blocks == nil || len(d.Blocks) != 0 || len(w) != 0 {
			t.Fatal(d, w, err)
		}
	}
	for _, src := range []string{"a\xff", "\x00", "\uffff", strings.Repeat("x", document.MaxBytes+1), strings.Repeat("\n", document.MaxNodes+1), strings.Repeat("》", document.MaxNodes)} {
		if _, _, err := Read(context.Background(), strings.NewReader(src), "aozora"); !errors.Is(err, document.ErrInvalid) {
			t.Fatal(err)
		}
	}
	for _, src := range []string{strings.Repeat("x", document.MaxBytes), strings.Repeat("\n", document.MaxNodes)} {
		if _, _, err := Read(context.Background(), strings.NewReader(src), "plaintext"); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Read(ctx, strings.NewReader("x"), "plaintext"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, _, err := Read(context.Background(), iotest.ErrReader(io.ErrUnexpectedEOF), "plaintext"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
}

func FuzzRead(f *testing.F) {
	for _, seed := range []string{"", "\ufeff光\r\n｜芽《め》［＃風］", "｜木《《》", "［＃中見出し］月［＃中見出し終わり］", "\xff"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		d, w, err := Read(context.Background(), strings.NewReader(src), "aozora")
		if err != nil {
			if !errors.Is(err, document.ErrInvalid) {
				t.Fatal(err)
			}
			return
		}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		k := 0
		for _, b := range d.Blocks {
			if b.Span.End > len(src) {
				t.Fatal(b.Span)
			}
			var rebuilt strings.Builder
			for _, n := range b.Inlines {
				part := n.Text
				if n.Type == "ruby" {
					part = "｜" + n.Text + "《" + n.Reading + "》"
				}
				if src[n.Span.Start:n.Span.End] != part {
					t.Fatal(n)
				}
				rebuilt.WriteString(part)
				if n.Type == "unknown" {
					if k >= len(w) || w[k].Span != n.Span || w[k].Severity != "warning" {
						t.Fatal(w, n)
					}
					k++
				}
			}
			raw := rebuilt.String()
			if b.Type == "heading" {
				raw = "［＃中見出し］" + raw + "［＃中見出し終わり］"
			}
			if raw != src[b.Span.Start:b.Span.End] {
				t.Fatal(b)
			}
		}
		if k != len(w) {
			t.Fatal(w)
		}
	})
}
