package reader

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/decode"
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
	for _, src := range []string{"｜《よみ》", "｜木《》", "｜木《よ", "｜木｜枝《えだ》", "｜草《く《さ》》", "。 《は》", "［＃とじない", "［＃中見出し］［＃中見出し終わり］", "［＃中見出し］一［＃中見出し終わり］二［＃中見出し終わり］"} {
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
	for _, seed := range []string{"", "\ufeff光\r\n｜芽《め》［＃風］", "｜木《《》", "［＃中見出し］月［＃中見出し終わり］", "\xff", "山の影《かげ》月《つき》", "［＃ここから小見出し］\r空\r\n光\n［＃ここで小見出し終わり］", "風《かぜ》［＃「風」は大見出し］", "#!fumiloom\ntitle: ｜光《ひかり》\nbad: yes\n#!end"} {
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
		if d.SchemaVersion == "0.4" {
			for _, diag := range w {
				if diag.Span.Start < 0 || diag.Span.End > len(src) {
					t.Fatal(diag)
				}
			}
			var check func(document.Inline)
			check = func(n document.Inline) {
				raw := src[n.Span.Start:n.Span.End]
				if n.Gaiji != nil && n.Gaiji.Raw != raw || (n.Type == "unknown" || n.Type == "text") && n.Text != raw || n.Type == "ruby" && !strings.HasSuffix(raw, "《"+n.Reading+"》") {
					t.Fatal(n, raw)
				}
				for _, m := range n.Marks {
					if src[m.Start:m.End] == "" {
						t.Fatal(m)
					}
				}
				for _, child := range n.Children {
					check(child)
				}
			}
			for _, b := range d.Blocks {
				for _, n := range b.Inlines {
					check(n)
				}
			}
			return
		}
		k := 0
		for k < len(w) && w[k].Code == "malformed-metadata" {
			if w[k].Span.End > len(src) {
				t.Fatal(w[k])
			}
			k++
		}
		for _, b := range d.Blocks {
			if b.Span.End > len(src) {
				t.Fatal(b.Span)
			}
			m2 := b.Layout != nil || b.Type == "boundary"
			var rebuilt strings.Builder
			for _, n := range b.Inlines {
				m2 = m2 || n.Layout != nil || n.Type == "image"
				part := n.Text
				if n.Type == "image" {
					part = src[n.Span.Start:n.Span.End]
					if !strings.HasPrefix(part, "［＃") {
						t.Fatal(n)
					}
				} else if n.Type == "ruby" {
					part = n.Text + "《" + n.Reading + "》"
					if strings.HasPrefix(src[n.Span.Start:], "｜") {
						part = "｜" + part
					}
				} else if n.Type == "break" {
					part = src[n.Span.Start:n.Span.End]
					if n.Text != "\n" || (part != "\n" && part != "\r" && part != "\r\n") {
						t.Fatal(n)
					}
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
			if m2 {
				continue
			}
			raw := rebuilt.String()
			if b.Type == "heading" {
				name := headingNames[b.Level-1]
				actual := src[b.Span.Start:b.Span.End]
				switch {
				case strings.HasPrefix(actual, "［＃ここから"+name+"］"):
					a := strings.TrimPrefix(actual, "［＃ここから"+name+"］")
					a = strings.TrimSuffix(a, "［＃ここで"+name+"終わり］")
					for _, sep := range []string{"\r\n", "\r", "\n"} {
						if strings.HasPrefix(a, sep) {
							a = a[len(sep):]
							break
						}
					}
					for _, sep := range []string{"\r\n", "\r", "\n"} {
						if strings.HasSuffix(a, sep) {
							a = a[:len(a)-len(sep)]
							break
						}
					}
					if a != raw {
						t.Fatal(b)
					}
					continue
				case strings.HasPrefix(actual, "［＃"+name+"］"):
					raw = "［＃" + name + "］" + raw + "［＃" + name + "終わり］"
				default:
					var base strings.Builder
					for _, n := range b.Inlines {
						base.WriteString(n.Text)
					}
					raw += "［＃「" + base.String() + "」は" + name + "］"
				}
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

func TestImplicitBases(t *testing.T) {
	for _, tc := range []struct{ prefix, base string }{
		{"山の", "仝々〆〇ヶ丘"}, {"蓮", "ひらがな"}, {"かな", "ミラー"}, {"霧 ", "Lamp"}, {"語", "Ｆｕｍｉ"}, {"波", "ｶﾞﾗｽ"}, {"波", "カ\u3099ラス"}, {"星", "e\u0301clair"}, {"谷の", "𠮷野"}, {"谷の", "\U0002EBF0野"}, {"谷の", "\U000323B0野"}, {"星の", "湖"},
	} {
		src := tc.prefix + tc.base + "《印》港《みなと》"
		d, w, err := Read(context.Background(), strings.NewReader(src), "aozora")
		if err != nil || len(w) != 0 {
			t.Fatal(src, w, err)
		}
		ns := d.Blocks[0].Inlines
		if len(ns) != 3 || ns[0].Text != tc.prefix || ns[1].Type != "ruby" || ns[1].Text != tc.base || ns[1].Reading != "印" || src[ns[1].Span.Start:ns[1].Span.End] != tc.base+"《印》" || ns[2].Text != "港" || ns[2].Reading != "みなと" {
			t.Fatal(src, ns)
		}
	}
}

func TestHeadingForms(t *testing.T) {
	for i, name := range []string{"大見出し", "中見出し", "小見出し"} {
		for _, src := range []string{"［＃" + name + "］岬《みさき》［＃" + name + "終わり］", "岬《みさき》［＃「岬」は" + name + "］", "［＃ここから" + name + "］\r岬《みさき》\r\n\n灯\r［＃ここで" + name + "終わり］"} {
			d, w, err := Read(context.Background(), strings.NewReader(src+"\r\n\n終"), "aozora")
			if err != nil || len(w) != 0 || len(d.Blocks) != 3 {
				t.Fatal(src, d, w, err)
			}
			b := d.Blocks[0]
			if b.Type != "heading" || b.Level != i+1 || b.Span.End != len(src) || b.Inlines[0].Text != "岬" || b.Inlines[0].Reading != "みさき" || len(d.Blocks[1].Inlines) != 0 {
				t.Fatal(b)
			}
			if strings.HasPrefix(src, "［＃ここから") {
				if len(b.Inlines) != 4 || b.Inlines[3].Text != "灯" {
					t.Fatal(b)
				}
				for j, want := range []string{"\r\n", "\n"} {
					n := b.Inlines[j+1]
					if n.Type != "break" || n.Text != "\n" || src[n.Span.Start:n.Span.End] != want {
						t.Fatal(n)
					}
				}
			}
		}
	}
}

func TestMalformedHeadings(t *testing.T) {
	for _, src := range []string{"空［＃「雲」は小見出し］", "［＃ここから大見出し］\n雲", "［＃ここから中見出し］\n灯\n［＃ここで大見出し終わり］", "［＃ここから中見出し］\n\n［＃ここで中見出し終わり］", "［＃ここで小見出し終わり］", "［＃中見出し］空［＃小見出し］風［＃小見出し終わり］［＃中見出し終わり］"} {
		d, w, err := Read(context.Background(), strings.NewReader(src), "aozora")
		if err != nil || len(w) == 0 || len(d.Blocks) != strings.Count(src, "\n")+1 {
			t.Fatal(src, w, err)
		}
		for _, b := range d.Blocks {
			if b.Type != "paragraph" {
				t.Fatal(b)
			}
			var restored strings.Builder
			for _, n := range b.Inlines {
				restored.WriteString(n.Text)
			}
			if restored.String() != src[b.Span.Start:b.Span.End] {
				t.Fatal(b)
			}
		}
	}
}

func TestLegacyManuscriptSpans(t *testing.T) {
	const raw = "\x90\xec\x81\x73\x82\xa9\x82\xed\x81\x74\r\n\x81\x6d\x81\x94\x8e\xb4\x81\x6e"
	for _, enc := range []string{"shift_jis", "cp932"} {
		d, w, err := ReadEncoded(context.Background(), iotest.OneByteReader(strings.NewReader(raw)), "aozora", enc)
		if err != nil || len(w) != 1 || len(d.Blocks) != 2 {
			t.Fatal(enc, w, err)
		}
		first, second := d.Blocks[0], d.Blocks[1]
		if first.Span != (document.Span{Start: 0, End: 10}) || first.Inlines[0].Span != first.Span || first.Inlines[0].Text != "川" || first.Inlines[0].Reading != "かわ" || second.Span != (document.Span{Start: 12, End: 20}) || second.Inlines[0].Text != "［＃雫］" || w[0].Span != second.Span {
			t.Fatal(enc, d, w)
		}
	}
}

func TestPositionedFailures(t *testing.T) {
	for _, tc := range []struct {
		src, encoding, code string
		span                document.Span
	}{
		{"［＃試験注記］\n\x00", "utf-8", "invalid-character", document.Span{Start: len("［＃試験注記］\n"), End: len("［＃試験注記］\n") + 1}},
		{"#!fumiloom\rtitle: \x90\xec\x0b\r#!end", "cp932", "invalid-character", document.Span{Start: 20, End: 21}},
		{strings.Repeat("\n", document.MaxNodes) + "A", "utf-8", "node-limit", document.Span{Start: document.MaxNodes, End: document.MaxNodes}},
	} {
		_, ds, err := ReadEncoded(context.Background(), strings.NewReader(tc.src), "aozora", tc.encoding)
		if !errors.Is(err, document.ErrInvalid) || len(ds) == 0 {
			t.Fatal(tc.code, ds, err)
		}
		last := ds[len(ds)-1]
		if last.Code != tc.code || last.Span != tc.span || last.Severity != "error" {
			t.Fatal(last, tc.span)
		}
		if strings.HasPrefix(tc.src, "［＃試験注記］") && (len(ds) != 2 || ds[0].Code != "unknown-annotation") {
			t.Fatal(ds)
		}
	}
}

func FuzzReadEncoded(f *testing.F) {
	const manuscript = "#!fumiloom\rlanguage: 川\r#!end\r［＃ここから中見出し］\n港《みなと》\r\n\n潮\r［＃ここで中見出し終わり］"
	legacy, err := hex.DecodeString("232166756d696c6f6f6d0d6c616e67756167653a2090ec0d2321656e640d816d819482b182b182a982e792868ca98f6f82b5816e0a8d60817382dd82c882c681740d0a0a92aa0d816d819482b182b182c592868ca98f6f82b58f4982ed82e8816e")
	if err != nil {
		f.Fatal(err)
	}
	for _, src := range []string{"\ufeff" + manuscript, string(legacy), "\x81\x30", "｜山《やま》", "\x00"} {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		for _, enc := range []string{"utf-8", "shift_jis", "cp932"} {
			d, ds, err := ReadEncoded(context.Background(), strings.NewReader(src), "aozora", enc)
			checkSpan := func(s document.Span) {
				t.Helper()
				if s.Start < 0 || s.End < s.Start || s.End > len(src) {
					t.Fatal(enc, s, len(src))
				}
			}
			for _, diag := range ds {
				checkSpan(diag.Span)
			}
			if err != nil {
				if !errors.Is(err, document.ErrInvalid) {
					t.Fatal(enc, err)
				}
				continue
			}
			if err := d.Validate(); err != nil {
				t.Fatal(enc, err)
			}
			for _, b := range d.Blocks {
				checkSpan(b.Span)
				for _, n := range b.Inlines {
					checkSpan(n.Span)
					literal := src[n.Span.Start:n.Span.End]
					if enc != "utf-8" {
						raw, _, err := decode.Read(context.Background(), strings.NewReader(literal), enc)
						if err != nil {
							t.Fatal(enc, n, err)
						}
						literal = raw.Text
					}
					switch n.Type {
					case "gaiji":
						if literal != n.Gaiji.Raw {
							t.Fatal(n, literal)
						}
					case "warichu", "group", "kanbun":
						if len(n.Children) == 0 || len(n.Marks) == 0 {
							t.Fatal(n, literal)
						}
					case "image":
						if !strings.HasPrefix(literal, "［＃") {
							t.Fatal(n, literal)
						}
					case "ruby":
						if len(n.Children) > 0 {
							if !strings.HasSuffix(literal, "《"+n.Reading+"》") {
								t.Fatal(n, literal)
							}
							continue
						}
						expected := n.Text + "《" + n.Reading + "》"
						if literal != expected && literal != "｜"+expected {
							t.Fatal(enc, n, literal)
						}
					case "break":
						if literal != "\r\n" && literal != "\r" && literal != "\n" {
							t.Fatal(enc, n, literal)
						}
					default:
						if literal != n.Text {
							t.Fatal(enc, n, literal)
						}
					}
				}
			}
		}
	})
}

func TestUnattachedReading(t *testing.T) {
	for _, tc := range []struct{ input, code string }{{"。 《灯》", "unsupported-ruby"}, {"。 《》", "malformed-ruby"}, {"《光", "malformed-ruby"}} {
		d, ds, err := Read(context.Background(), strings.NewReader(tc.input), "aozora")
		if err != nil || len(ds) != 1 || ds[0].Code != tc.code {
			t.Fatal(tc.input, ds, err)
		}
		ns := d.Blocks[0].Inlines
		if n := ns[len(ns)-1]; n.Type != "unknown" || n.Span != ds[0].Span || n.Text != tc.input[n.Span.Start:n.Span.End] {
			t.Fatal(tc.input, n)
		}
	}
}

func TestCP932HalfwidthRuby(t *testing.T) {
	const input = "A\xb6\xde\xd7\xbd\x81\x73\x82\xaa\x82\xe7\x82\xb7\x81\x74"
	d, ds, err := ReadEncoded(context.Background(), strings.NewReader(input), "aozora", "cp932")
	if err != nil || len(ds) != 0 || len(d.Blocks[0].Inlines) != 2 {
		t.Fatal(d, ds, err)
	}
	n := d.Blocks[0].Inlines[1]
	if n.Type != "ruby" || n.Text != "ｶﾞﾗｽ" || n.Reading != "がらす" || n.Span != (document.Span{Start: 1, End: len(input)}) {
		t.Fatal(n)
	}
}
