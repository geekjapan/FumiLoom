package reader

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/resource"
)

func TestMarkupProfile(t *testing.T) {
	input := "<!doctype html><HTML lang='en'><head><title>A &amp; B</title><meta name='author' content='M'></head><BODY><H6>L</h6><ol start='4'><li><blockquote><p><strong><em>A</em></strong><br><a href='https://example.invalid/a'>B</a></p></blockquote></li></ol><hr><pre><code>a\n  b</code></pre><p><ruby>字<rt>じ</rt></ruby> &copy; <code>&lt;x&gt;</code></p></body></html>"
	d, ds, e := ReadMarkup(t.Context(), strings.NewReader(input), "html", "utf-8")
	if e != nil || len(ds) != 0 {
		t.Fatalf("%v %v", ds, e)
	}
	if d.Metadata.Title != "A & B" || d.Metadata.Language != "en" || d.Metadata.Authors[0] != "M" || len(d.Blocks) != 5 || d.Blocks[0].Level != 6 {
		t.Fatalf("%+v", d)
	}
	list := d.Blocks[1]
	p := list.Children[0].Children[0].Children[0]
	if !list.Ordered || list.Start != 4 || list.Children[0].Type != "item" || list.Children[0].Children[0].Type != "quote" || p.Inlines[0].Type != "strong" || p.Inlines[0].Children[0].Type != "emphasis" || p.Inlines[1].Type != "break" || p.Inlines[2].Href != "https://example.invalid/a" {
		t.Fatalf("%+v", list)
	}
	if d.Blocks[2].Type != "rule" || d.Blocks[3].Inlines[0].Text != "a\n  b" || d.Blocks[4].Inlines[0].Reading != "じ" || d.Blocks[4].Inlines[1].Text != " © " || d.Blocks[4].Inlines[2].Text != "<x>" {
		t.Fatalf("%+v", d.Blocks)
	}
}

func TestMarkupSourceAndLoss(t *testing.T) {
	input := []byte("<P>\x82\xa0&amp;\r\n<custom>z</custom></P>")
	d, ds, e := ReadMarkup(t.Context(), bytes.NewReader(input), "html", "cp932")
	if e != nil || len(ds) != 1 {
		t.Fatalf("%v %v", ds, e)
	}
	ns := d.Blocks[0].Inlines
	if len(ns) != 3 || ns[0].Text != "あ&" || ns[0].Span != (document.Span{Start: 3, End: 10}) || ns[1].Type != "softbreak" || ns[1].Span != (document.Span{Start: 10, End: 12}) || ds[0].Span != (document.Span{Start: 12, End: 30}) {
		t.Fatalf("%+v %+v", ns, ds)
	}
}
func TestMarkupSafetyAndXML(t *testing.T) {
	header := "<html xmlns='http://www.w3.org/1999/xhtml'>"
	for _, test := range []struct{ fmt, src string }{
		{"html", "<p>unclosed"}, {"html", "<div><script></script></div>"}, {"html", "<img src='https://example.invalid/a.png'>"}, {"html", "<a href='file:///tmp/a'>unsafe</a>"}, {"html", "<p onclick='unused'>x</p>"}, {"html", "<!DOCTYPE html SYSTEM 'unused'><p>x</p>"}, {"html", "<img src='data:image/png;base64,?'>"}, {"html", strings.Repeat("<span>", 80) + strings.Repeat("</span>", 80)}, {"html", "<input>"}, {"xhtml", "<p/>"}, {"xhtml", header + "<p>&copy;</p></html>"}, {"xhtml", header + "<P>x</p></html>"}, {"xhtml", header + "<br></html>"}, {"xhtml", header + "<p id='a' id='b'/></html>"}, {"xhtml", header + "</html>" + header + "</html>"}, {"xhtml", header + "<?stylesheet unused?></html>"},
	} {
		_, ds, e := ReadMarkup(t.Context(), strings.NewReader(test.src), test.fmt, "")
		if e == nil || len(ds) == 0 || ds[len(ds)-1].Severity != "error" {
			t.Errorf("%s: %v %v", test.src, ds, e)
		}
	}
	input := "<?xml version='1.0'?>" + header + "<body><p>A&#169;<br/></p></body></html>"
	d, ds, e := ReadMarkup(t.Context(), strings.NewReader(input), "xhtml", "")
	if e != nil || len(ds) > 0 || d.Blocks[0].Inlines[0].Text != "A©" {
		t.Fatalf("%v %v", ds, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, e := ReadMarkup(ctx, strings.NewReader(input), "xhtml", ""); e != context.Canceled {
		t.Fatal(e)
	}
}
func TestMarkupEmbeddedImage(t *testing.T) {
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		media string
		ok    bool
	}{{"png", true}, {"jpeg", false}} {
		tag := "<img src='data:image/" + test.media + ";base64," + base64.StdEncoding.EncodeToString(img.Bytes()) + "' alt='灯'>"
		d, ds, e := ReadMarkup(t.Context(), strings.NewReader("<figure>"+tag+"</figure><p>"+tag+"</p>"), "html", "")
		if e != nil || len(ds) > 0 || len(d.Resources) != 1 {
			t.Fatalf("%v %v", ds, e)
		}
		ds, e = resource.Resolve(t.Context(), d, nil)
		if test.ok {
			if e != nil || len(ds) != 0 || d.Resources[0].Width != 2 || d.Resources[0].Height != 3 || !bytes.Equal(img.Bytes(), d.Resources[0].Data) || d.Blocks[0].Type != "image" {
				t.Fatalf("%v %v", ds, e)
			}
		} else if e == nil {
			t.Fatal("accepted mismatched MIME")
		}
	}
}

func FuzzMarkup(f *testing.F) {
	for _, s := range []string{"<P>縁&amp;\r\nね</P>", "<html xmlns='http://www.w3.org/1999/xhtml'><body><h3>港</h3></body></html>", "<ol start='2'><li><code>日</code></li></ol>", "<?xml version='1.0'?><html/>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, format := range []string{"html", "xhtml"} {
			d, ds, e := ReadMarkup(t.Context(), strings.NewReader(s), format, "utf-8")
			if e == nil {
				if d == nil || d.Validate() != nil {
					t.Fatal("invalid successful read")
				}
			}
			for _, diag := range ds {
				if diag.Span.Start < 0 || diag.Span.End < diag.Span.Start || diag.Span.End > len(s) {
					t.Fatalf("span %+v exceeds input", diag.Span)
				}
			}
		}
	})
}

func TestMarkupAnchorLoss(t *testing.T) {
	for _, id := range []string{"author-title", "heading-4", "heading-1"} {
		input := "<h2 id='" + id + "'>題</h2><p><a href='#" + id + "'>参照</a></p>"
		d, ds, e := ReadMarkup(t.Context(), strings.NewReader(input), "html", "")
		if e != nil || d.Blocks[1].Inlines[0].Href != "#"+id {
			t.Fatalf("%s: %v", id, e)
		}
		if id == "heading-1" {
			if len(ds) != 0 {
				t.Fatal(ds)
			}
		} else if len(ds) != 1 || ds[0].Severity != "warning" || ds[0].Span.Start != 0 {
			t.Fatal(ds)
		}
	}
}
