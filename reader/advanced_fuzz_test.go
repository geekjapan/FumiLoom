package reader

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
)

// Check nested source ranges against the original bytes, independently of the IR validator.
func FuzzAdvancedInline(f *testing.F) {
	for _, s := range []string{"［＃縦中横］1［＃太字］2［＃太字終わり］［＃縦中横終わり］", "｜※［＃高、U+20BB7］野《よしの》", "葛\U000e0100《かずら》", "［＃割り注］水［＃改行］山［＃割り注終わり］", "見［＃（ミル）］［＃レ］川", "※［＃外字（i.png）入る］", "［＃太字］［＃割り注］山［＃太字終わり］［＃割り注終わり］", "\ufeffか\u3099\r\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		doc, diagnostics, err := Read(t.Context(), strings.NewReader(input), "aozora")
		if err != nil {
			if !errors.Is(err, document.ErrInvalid) {
				t.Fatal(err)
			}
			return
		}
		again, second, err := Read(t.Context(), strings.NewReader(input), "aozora")
		if err != nil || !reflect.DeepEqual(doc, again) || !reflect.DeepEqual(diagnostics, second) {
			t.Fatal("parse is not reproducible")
		}
		slice := func(span document.Span) string {
			t.Helper()
			if span.Start < 0 || span.End < span.Start || span.End > len(input) || !utf8.ValidString(input[span.Start:span.End]) {
				t.Fatalf("invalid UTF-8 source span %+v", span)
			}
			return input[span.Start:span.End]
		}
		var verify func([]document.Inline)
		verify = func(nodes []document.Inline) {
			for _, n := range nodes {
				raw := slice(n.Span)
				if n.Gaiji != nil && n.Gaiji.Raw != raw || n.Type == "unknown" && n.Text != raw {
					t.Fatalf("lost literal at %+v", n.Span)
				}
				for _, mark := range n.Marks {
					if slice(mark) == "" {
						t.Fatal("empty marker")
					}
				}
				verify(n.Children)
			}
		}
		for _, block := range doc.Blocks {
			slice(block.Span)
			verify(block.Inlines)
		}
		for _, diagnostic := range diagnostics {
			slice(diagnostic.Span)
		}
	})
}
