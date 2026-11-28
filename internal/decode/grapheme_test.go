package decode

import (
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/internal/grapheme"
)

// Each cluster must map to a standalone, independently decodable source slice.
func FuzzClusterOffsets(f *testing.F) {
	for _, seed := range []string{"", "\ufeff葛\U000e0100か\u3099\r\n𠮷", "𠮷\U000e01ef", "🇯🇵", "👩‍💻", "※［＃補助漢字、U+20BB7］", "\x82\xa0\x82\xa2\r\n", "\xfa\x40", "\xed\xa0\x80"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 4096 {
			t.Skip("cluster-slice oracle is limited to 4 KiB")
		}
		for _, enc := range []string{"utf-8", "shift_jis", "cp932"} {
			source, _, err := Read(t.Context(), strings.NewReader(raw), enc)
			if err != nil {
				continue
			}
			next := source.Offset(0)
			for start, end := range grapheme.Clusters(source.Text) {
				left, right := source.Offset(start), source.Offset(end)
				if left != next || right <= left || right > len(raw) {
					t.Fatalf("%s: discontinuous source span %d..%d after %d", enc, left, right, next)
				}
				// A prefix prevents an interior U+FEFF from becoming an input BOM.
				part, _, err := Read(t.Context(), strings.NewReader("x"+raw[left:right]), enc)
				if err != nil || part.Text != "x"+source.Text[start:end] {
					t.Fatalf("%s: cluster does not round-trip at %d..%d", enc, left, right)
				}
				next = right
			}
			if next != len(raw) {
				t.Fatalf("%s: source ends at %d instead of %d", enc, next, len(raw))
			}
		}
	})
}
