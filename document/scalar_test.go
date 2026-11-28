package document

import "testing"

func TestXMLCharacterDomain(t *testing.T) {
	for _, tc := range []struct {
		r       rune
		allowed bool
	}{
		{0x9, true}, {0, false}, {0xd800, false}, {0xdfff, false},
		{0xfdd0, true}, {0xfffe, false}, {0xffff, false},
		{0x1fffe, true}, {0x10ffff, true}, {0x110000, false},
	} {
		if got := ValidRune(tc.r); got != tc.allowed {
			t.Errorf("XML 1.0 Char U+%04X: got %t, want %t", tc.r, got, tc.allowed)
		}
	}
}
