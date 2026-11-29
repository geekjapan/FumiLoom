package gaiji

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

const header = "fumiloom-gaiji-v1\t独立試験表\t1\tMIT\n"

func TestResolution(t *testing.T) {
	src := header + "name:雪印\tU+2744\njis:2-01-01\tU+20089\njis:1-16-2\tU+2603\n"
	m, err := Load(context.Background(), strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ body, status, value, desc, code string }{
		{"灯、U+706F、35-7", "resolved", "灯", "灯", "U+706F"},
		{"U+20089", "resolved", "𠂉", "", "U+20089"},
		{"雪印", "resolved", "❄", "雪印", ""},
		{"「山」、1-27-19", "resolved", "山", "「山」", "1-27-19"},
		{"外字、第４水準2-1-1", "resolved", "𠂉", "外字", "2-1-1"},
		{"外字、第4水準1-1-1", "invalid", "", "外字", "第4水準1-1-1"},
		{"外字、第3水準1-84-07", "unresolved", "", "外字", "1-84-07"},
		{"衝突、1-16-02", "ambiguous", "", "衝突", "1-16-02"},
		{"候補、U+2615、U+2618", "ambiguous", "", "候補", "U+2615、U+2618"},
		{"欠番、2-94-94", "unresolved", "", "欠番", "2-94-94"},
		{"「記号、U+2615」、U+5C71", "resolved", "山", "「記号、U+2615」", "U+5C71"},
		{"独立例、U+2605、4-本文-2", "resolved", "★", "独立例", "U+2605"},
		{"雪印、3-脚注-9", "resolved", "❄", "雪印", ""},
		{"未詳、7-脚注-1", "unresolved", "", "未詳", ""},
		{"入力、1-abc-7", "invalid", "", "入力", "1-abc-7"},
		{"未詳、13-中-4", "unresolved", "", "未詳", ""},
		{"入力、U+DFFF", "invalid", "", "入力", "U+DFFF"},
		{"入力、U+0000", "invalid", "", "入力", "U+0000"},
		{"入力、U+110000", "invalid", "", "入力", "U+110000"},
		{"入力、U+FFFFFFFF", "invalid", "", "入力", "U+FFFFFFFF"},
		{"入力、1-0-94", "invalid", "", "入力", "1-0-94"},
		{"入力、2-1-95", "invalid", "", "入力", "2-1-95"},
	} {
		raw := "※［＃" + tc.body + "］"
		g := Parse(tc.body, raw)
		m.resolve(g)
		if g.Status != tc.status || g.Value != tc.value || g.Description != tc.desc || g.Raw != raw || g.Code != tc.code {
			t.Errorf("%s: %+v", raw, g)
		}
		if g.Value == "𠂉" && tc.code == "2-1-1" && g.Provenance != fmt.Sprintf("独立試験表 / 1 / MIT / sha256:%x", sha256.Sum256([]byte(src))) {
			t.Error(g.Provenance)
		}
	}
}

func TestInvalidMapping(t *testing.T) {
	for _, src := range []string{"", header + "jis:1-1-1\tU+5C71\njis:1-01-01\tU+5C71\n", header + "jis:3-3-3\tU+5C71\n", header + "name:\tU+5C71\n", header + "name:x\tU+D800\n", header + "name:x\tU+FFFF\n", header + "name:\xff\tU+5C71\n", header + "name:\x00\tU+5C71\n", header + "name:x\t" + strings.Repeat("U+5C71 ", 16) + "U+0041\n", header + strings.Repeat("a", 4096)} {
		if _, err := Load(context.Background(), strings.NewReader(src)); !errors.Is(err, ErrInvalidMap) {
			t.Errorf("invalid map accepted or wrong error: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Load(ctx, strings.NewReader(header)); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func FuzzGaiji(f *testing.F) {
	for _, s := range []string{"雪印、U+2744", "候補、U+2615、U+2618", "外字、第４水準2-1-1", header + "jis:2-1-1\tU+20089\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		raw := "※［＃" + s + "］"
		g := Parse(s, raw)
		m, _ := Load(context.Background(), strings.NewReader(s))
		m.resolve(g)
		if g.Raw != raw || (g.Status == "resolved") != (g.Value != "" && g.Provenance != "") {
			t.Fatal(g)
		}
	})
}

func TestMappingLimits(t *testing.T) {
	for _, tc := range []struct {
		name           string
		count, padding int
		ok             bool
	}{
		{"last entry", 8192, 0, true},
		{"extra entry", 8193, 0, false},
		{"oversized file", 7500, 140, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var src strings.Builder
			src.WriteString(header)
			for i := range tc.count {
				fmt.Fprintf(&src, "name:%d%s\tU+2744\n", i, strings.Repeat("a", tc.padding))
			}
			_, err := Load(context.Background(), strings.NewReader(src.String()))
			if (err == nil) != tc.ok || err != nil && !errors.Is(err, ErrInvalidMap) {
				t.Fatal(err)
			}
		})
	}
}

func TestResolveNestedBlock(t *testing.T) {
	raw := "※［＃星、U+2605］"
	s := document.Span{End: len(raw)}
	node := document.Inline{Type: "gaiji", Gaiji: Parse("星、U+2605", raw), Span: s}
	d := &document.Document{SchemaVersion: document.SchemaVersion, Metadata: document.Metadata{Title: "本", Language: "ja"}, Blocks: []document.Block{{Type: "quote", Source: "a.txt", Span: s, Children: []document.Block{{Type: "paragraph", Span: s, Inlines: []document.Inline{node}}}}}}
	ds, err := Resolve(t.Context(), d, nil, "resolve")
	if err != nil || len(ds) != 0 || node.Gaiji.Value != "★" {
		t.Fatalf("%v %v %+v", ds, err, node.Gaiji)
	}
	node.Gaiji.Code = "U+DFFF"
	ds, err = Resolve(t.Context(), d, nil, "resolve")
	if err != nil || len(ds) != 1 || ds[0].Source != "a.txt" || ds[0].Span != s {
		t.Fatalf("%v %v", ds, err)
	}
}
