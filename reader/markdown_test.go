package reader

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func TestMarkdownStructure(t *testing.T) {
	input := "\ufeff#!fumiloom\ntitle: 沿岸線\n#!end\n###### 岬 ####\n\n港\n===\n\n> 3. north\n>    - pier\n> 4. east\n\n----\n\n~~~\nraw *x*\n~~~\n"
	d, ds, err := ReadMarkdown(context.Background(), strings.NewReader(input), "utf-8")
	if err != nil || len(ds) != 0 {
		t.Fatal(ds, err)
	}
	if d.Metadata.Title != "沿岸線" || len(d.Blocks) != 5 {
		t.Fatal(d)
	}
	h := d.Blocks[0]
	if h.Level != 6 || h.Inlines[0].Text != "岬" || input[h.Inlines[0].Span.Start:h.Inlines[0].Span.End] != "岬" {
		t.Fatal(h)
	}
	if d.Blocks[1].Level != 1 || d.Blocks[1].Inlines[0].Text != "港" {
		t.Fatal(d.Blocks[1])
	}
	q := d.Blocks[2]
	list := q.Children[0]
	if q.Type != "quote" || list.Type != "list" || !list.Ordered || list.Start != 3 || len(list.Children) != 2 {
		t.Fatal(q)
	}
	nested := list.Children[0].Children[1]
	if nested.Ordered || nested.Children[0].Children[0].Inlines[0].Text != "pier" {
		t.Fatal(nested)
	}
	if d.Blocks[3].Type != "rule" || d.Blocks[4].Inlines[0].Text != "raw *x*\n" {
		t.Fatal(d.Blocks)
	}
}

func TestMarkdownInlineAndOriginalBytes(t *testing.T) {
	input := []byte("*")
	input = append(input, 0x82, 0xa0)
	input = append(input, []byte("* **B**  \r\nC\r\n` D ` [E](https://example.org/a) ![F](fig.png) \\* &amp; &#x30AA;")...)
	d, ds, err := ReadMarkdown(context.Background(), bytes.NewReader(input), "cp932")
	if err != nil || len(ds) > 0 {
		t.Fatal(ds, err)
	}
	in := d.Blocks[0].Inlines
	if in[0].Type != "emphasis" || in[0].Children[0].Text != "あ" || in[0].Children[0].Span != (document.Span{Start: 1, End: 3}) {
		t.Fatal(in)
	}
	if in[2].Type != "strong" || in[3].Type != "break" || string(input[in[3].Span.Start:in[3].Span.End]) != "  \r\n" || in[5].Type != "softbreak" {
		t.Fatal(in)
	}
	if in[6].Type != "code" || in[6].Text != "D" || in[8].Href != "https://example.org/a" || in[10].Text != "F" || d.Resources[0].Path != "fig.png" || in[11].Text != " * & オ" {
		t.Fatal(in)
	}
}

func TestMarkdownUnsupported(t *testing.T) {
	for _, src := range []string{"[site](safe.md \"title\")", "<iframe src='x'>", "[note][id]", "[note]: elsewhere", "~~gone~~", "    *literal*", "|---|---|"} {
		d, ds, err := ReadMarkdown(context.Background(), strings.NewReader(src), "")
		if err != nil || len(ds) == 0 || len(d.Resources) != 0 || len(d.Blocks) != 1 || len(d.Blocks[0].Inlines) != 1 || d.Blocks[0].Inlines[0].Text != src {
			t.Errorf("%q: %#v %v %v", src, d, ds, err)
		}
	}
}

func TestMarkdownLimits(t *testing.T) {
	for _, src := range []string{strings.Repeat(">", document.MaxBlockDepth+1) + "x", "\x00", strings.Repeat("[", document.MaxNodes+1)} {
		_, _, err := ReadMarkdown(context.Background(), strings.NewReader(src), "")
		if !errors.Is(err, document.ErrInvalid) {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := ReadMarkdown(ctx, strings.NewReader("x"), ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func FuzzMarkdown(f *testing.F) {
	for _, s := range []string{"", "\ufeff## 峠", "- > `x`", "![road](a.png)", "&_x; [a](a_(b)) **x**", "~~~\r\n\r"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, p []byte) {
		if len(p) > 65536 {
			return
		}
		d, ds, err := ReadMarkdown(context.Background(), bytes.NewReader(p), "utf-8")
		for _, x := range ds {
			if x.Span.Start < 0 || x.Span.End < x.Span.Start || x.Span.End > len(p) {
				t.Fatal(x)
			}
		}
		if err == nil {
			if err := d.Validate(); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestMarkdownOpaqueSource(t *testing.T) {
	src := "<script>\n\n![outside](photo.png) **words**\n</script>\n\n`x\\` *y*"
	d, ds, err := ReadMarkdown(context.Background(), strings.NewReader(src), "")
	if err != nil || len(ds) != 1 || len(d.Resources) != 0 || len(d.Blocks) != 2 {
		t.Fatal(d, ds, err)
	}
	in := d.Blocks[1].Inlines
	if in[0].Type != "code" || in[0].Text != "x\\" || in[2].Type != "emphasis" {
		t.Fatal(in)
	}
}

func TestMarkdownNamedEntities(t *testing.T) {
	d, ds, err := ReadMarkdown(context.Background(), strings.NewReader("&amp; &semi; &not-a-name; &notreally; &notin; &#0; \u00a0"), "")
	if err != nil || len(ds) != 0 || d.Blocks[0].Inlines[0].Text != "& ; &not-a-name; &notreally; ∉ � \u00a0" {
		t.Fatal(d, ds, err)
	}
}

func TestMarkdownEmptyItemAndUnclosedCode(t *testing.T) {
	for _, src := range []string{"- \n- x", "- ~~~\n  contents\n", "> ~~~\n> contents\n"} {
		d, ds, err := ReadMarkdown(context.Background(), strings.NewReader(src), "")
		if err != nil || len(ds) != 0 || len(d.Blocks) != 1 {
			t.Fatal(src, d, ds, err)
		}
		if strings.HasPrefix(src, "- ") && d.Blocks[0].Type != "list" {
			t.Fatal(src, d)
		}
	}
}

func TestMarkdownRejectUnsafeDestination(t *testing.T) {
	for _, src := range []string{"[site](jav&#x61;script:run)", "![pic](../outside.png)", "![pic](<https://example.org/r.png>)", "![p](/private/a.png)", "[q](javascript:xyz \"title\")", "[q](file:///etc)", "![q](data:image/png,xyz)"} {
		input := "丘 " + src
		d, ds, err := ReadMarkdown(context.Background(), strings.NewReader(input), "")
		if d != nil || !errors.Is(err, document.ErrInvalid) || len(ds) != 1 || ds[0].Severity != "error" || ds[0].Span != (document.Span{Start: len("丘 "), End: len(input)}) {
			t.Errorf("%q: %v %#v %v", src, d, ds, err)
		}
	}
}

func TestMarkdownParagraphContinuation(t *testing.T) {
	src := "> quoted\nlazy\n> still quoted\n\nplain\n2. item\n1. new list\n\n[port](<https://example.org/a)b(>)"
	d, ds, err := ReadMarkdown(context.Background(), strings.NewReader(src), "")
	if err != nil || len(ds) != 0 || len(d.Blocks) != 4 {
		t.Fatal(d, ds, err)
	}
	q := d.Blocks[0].Children[0].Inlines
	if len(q) != 5 || q[2].Text != "lazy" || q[4].Text != "still quoted" || d.Blocks[1].Inlines[2].Text != "2. item" || d.Blocks[2].Type != "list" || d.Blocks[3].Inlines[0].Href != "https://example.org/a)b(" {
		t.Fatal(d.Blocks)
	}
}
