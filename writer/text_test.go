package writer_test

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/reader"
	"github.com/geekjapan/FumiLoom/writer"
)

func markdownDocument(t *testing.T, s string) *document.Document {
	t.Helper()
	d, ds, err := reader.Read(context.Background(), strings.NewReader(s), "markdown")
	if err != nil || len(ds) > 0 {
		t.Fatalf("read %q: %+v, %v", s, ds, err)
	}
	return d
}

func textOutput(t *testing.T, format string, d *document.Document) string {
	t.Helper()
	var buf bytes.Buffer
	if err := writer.Write(context.Background(), &buf, format, d); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func clearTextSpans(d *document.Document) {
	var clear func([]document.Inline)
	clear = func(nodes []document.Inline) {
		for i := range nodes {
			nodes[i].Span = document.Span{}
			clear(nodes[i].Children)
		}
	}
	for b := range document.WalkBlocks(d.Blocks) {
		b.Span = document.Span{}
		clear(b.Inlines)
	}
}

func TestMarkdownTextRoundTrip(t *testing.T) {
	for _, source := range []string{
		"#!fumiloom\ntitle: 港\nauthor: 一\nauthor: 二\nlanguage: en-US\nidentifier: id:1\n#!end\n###### Japanese 港\n\n> 3. *赤*と**白**\n>    - [資料](<https://example.invalid/a?x=1&amp;y=2>)\n>    - light\n\n---\n\n文\\\n改行\n次\n\n````\n```\n````\n",
		"\\#\\!fumiloom\n\n\\<script\\>\\[標\\]\\(a\\)\n\n`` `木` ``\n\n- 単独\n\n+ 別の一覧\n",
		"*外 **内** 外*\n\n**_青_**\n\n*赤*_青_\n",
	} {
		d := markdownDocument(t, source)
		out := textOutput(t, "markdown", d)
		again := markdownDocument(t, out)
		clearTextSpans(d)
		clearTextSpans(again)
		if !reflect.DeepEqual(d, again) {
			t.Fatalf("round trip changed nodes\nsource: %s\noutput: %s\nwant %#v\ngot %#v", source, out, d.Blocks, again.Blocks)
		}
	}
}

func TestTextLegacyRubyAndImageFallback(t *testing.T) {
	id := document.ResourceID("img/local.png")
	d := &document.Document{SchemaVersion: "0.3", Metadata: document.Metadata{Title: "海", Language: "ja"}, WritingMode: "vertical", Resources: []document.Resource{{ID: id, Path: "img/local.png"}}, Blocks: []document.Block{
		{Type: "paragraph", Span: document.Span{Start: 1, End: 9}, Inlines: []document.Inline{
			{Type: "ruby", Text: "海", Reading: "うみ", Span: document.Span{Start: 1, End: 5}},
			{Type: "image", Text: "港", ResourceID: id, Span: document.Span{Start: 5, End: 9}},
		}},
	}}
	for _, format := range []string{"txt", "markdown"} {
		out := textOutput(t, format, d)
		want := "#!fumiloom\ntitle: 海\nlanguage: ja\n#!end\n海（うみ）［画像：港］\n"
		if out != want {
			t.Fatalf("%s: %q", format, out)
		}
		ds := writer.Diagnostics(format, d)
		if len(ds) != 3 || ds[0].Code != "FL-W-OUTPUT-WRITING-MODE" || ds[1].Code != "FL-W-OUTPUT-RUBY" || ds[1].Span != d.Blocks[0].Inlines[0].Span || ds[2].Code != "FL-W-OUTPUT-IMAGE" || ds[2].Span != d.Blocks[0].Inlines[1].Span {
			t.Fatalf("%s diagnostics %+v", format, ds)
		}
	}
}

func TestTXTBodyAndMetadata(t *testing.T) {
	d := markdownDocument(t, "#!fumiloom\ntitle: A\nlanguage: ja\n#!end\n## 灯\n\n> 4. [波](https://example.invalid)\n\n```\n道\n```\n")
	d.Metadata.Title = "  A\r\n#!end "
	out := textOutput(t, "txt", d)
	want := "#!fumiloom\ntitle: A #!end\nlanguage: ja\n#!end\n## 灯\n> 4. 波 (https://example.invalid)\n道\n"
	if out != want {
		t.Fatalf("%q", out)
	}
	ds := writer.Diagnostics("txt", d)
	if len(ds) != 6 || ds[0].Code != "FL-W-OUTPUT-METADATA" {
		t.Fatalf("%+v", ds)
	}
}

func TestMarkdownAdjacentCodeAndPassiveHeader(t *testing.T) {
	d := markdownDocument(t, "alpha beta\n")
	d.Metadata.Title = "<script>run</script> ![img](https://example.invalid)"
	d.Blocks[0].Inlines = []document.Inline{
		{Type: "code", Text: "x`", Span: document.Span{Start: 0, End: 2}},
		{Type: "code", Text: "`y", Span: document.Span{Start: 2, End: 4}},
	}
	out := textOutput(t, "markdown", d)
	if !strings.Contains(out, `\<script\>run\</script\>`) || strings.Contains(out, "![img]") {
		t.Fatalf("active syntax %q", out)
	}
	back := markdownDocument(t, out)
	nodes := back.Blocks[0].Inlines
	if len(nodes) != 1 || nodes[0].Type != "code" || nodes[0].Text != "x``y" {
		t.Fatalf("%+v", nodes)
	}
	if ds := writer.Diagnostics("markdown", d); len(ds) != 1 || ds[0].Code != "FL-W-OUTPUT-METADATA" {
		t.Fatalf("%+v", ds)
	}
}

func TestMarkdownContainerBoundaries(t *testing.T) {
	for _, tt := range []struct{ body, visible, code string }{
		{"begin<br/>", "begin\n", "FL-W-OUTPUT-BREAK"},
		{"<em>before<br/>after</em>", "before\nafter", "FL-W-OUTPUT-INLINE-FORMAT"},
		{"<strong><em>x</em>y</strong>", "xy", ""},
		{"A<em>（x）</em>B", "A（x）B", ""},
		{"<strong><em>x</em><em>y</em></strong>", "xy", "FL-W-OUTPUT-INLINE-FORMAT"},
	} {
		d, ds, err := reader.Read(context.Background(), strings.NewReader("<p>"+tt.body+"</p>"), "html")
		if err != nil || len(ds) > 0 {
			t.Fatalf("read %q: %+v %v", tt.body, ds, err)
		}
		out := textOutput(t, "markdown", d)
		again := markdownDocument(t, out)
		var value strings.Builder
		for _, n := range again.Blocks[0].Inlines {
			value.WriteString(n.PlainText())
		}
		if value.String() != tt.visible {
			t.Fatalf("%q => %q yielding %q", tt.body, out, value.String())
		}
		ds = writer.Diagnostics("markdown", d)
		if tt.code == "" {
			clearTextSpans(d)
			clearTextSpans(again)
			if len(ds) > 0 || !reflect.DeepEqual(d.Blocks, again.Blocks) {
				t.Fatalf("%q did not round-trip: %+v %q", tt.body, ds, out)
			}
		} else if len(ds) != 1 || ds[0].Code != tt.code || ds[0].Span.End <= ds[0].Span.Start {
			t.Fatalf("%q %+v", tt.body, ds)
		}
	}
}

func TestHTMLEmptyListItemsMarkdownRoundTrip(t *testing.T) {
	source := "<ul><li></li><li>港</li><li></li></ul>"
	d, ds, err := reader.ReadMarkup(t.Context(), strings.NewReader(source), "html", "")
	if err != nil || len(ds) != 0 {
		t.Fatal(ds, err)
	}
	again := markdownDocument(t, textOutput(t, "markdown", d))
	if len(again.Blocks) != 1 || again.Blocks[0].Type != "list" {
		t.Fatal(again.Blocks)
	}
	items := again.Blocks[0].Children
	if len(items) != 3 || len(items[0].Children) != 0 || len(items[2].Children) != 0 ||
		len(items[1].Children) != 1 || len(items[1].Children[0].Inlines) != 1 || items[1].Children[0].Inlines[0].Text != "港" {
		t.Fatal(items)
	}
}
