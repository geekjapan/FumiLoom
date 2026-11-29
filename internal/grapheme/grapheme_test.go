package grapheme

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestUnicodeConformance(t *testing.T) {
	data, err := os.ReadFile("testdata/GraphemeBreakTest.txt")
	if err != nil {
		t.Fatal(err)
	}
	cases := 0
	for n, line := range strings.Split(string(data), "\n") {
		rule, _, _ := strings.Cut(line, "#")
		fields := strings.Fields(rule)
		if len(fields) == 0 {
			continue
		}
		var input strings.Builder
		var boundaries []int
		for _, field := range fields {
			switch field {
			case "÷":
				boundaries = append(boundaries, input.Len())
			case "×":
			default:
				cp, err := strconv.ParseUint(field, 16, 32)
				if err != nil {
					t.Fatalf("line %d: %v", n+1, err)
				}
				input.WriteRune(rune(cp))
			}
		}
		got := []int{0}
		for start, end := range Clusters(input.String()) {
			if start != got[len(got)-1] {
				t.Fatalf("line %d: discontinuity at %d", n+1, start)
			}
			got = append(got, end)
		}
		if !slices.Equal(got, boundaries) {
			t.Errorf("line %d %q: got %v want %v", n+1, input.String(), got, boundaries)
		}
		cases++
	}
	if cases != 766 {
		t.Fatalf("conformance file has %d cases", cases)
	}
}

func TestVariations(t *testing.T) {
	for _, tc := range []struct {
		input, original, status string
	}{
		{"前葛\U000E0100後", "葛\U000E0100", Registered},
		{"前葛\U000E01EF後", "葛\U000E01EF", Unregistered},
		{"前A\U000E0100後", "\U000E0100", Misplaced},
		{"\U000E0100", "\U000E0100", Misplaced},
		{"葛\u0301\U000E0100", "\U000E0100", Misplaced},
		{"\uF900\U000E0100", "\U000E0100", Misplaced},
		{"〇\U000E01EF", "〇\U000E01EF", Unregistered},
	} {
		got := slices.Collect(Variations(tc.input))
		if len(got) != 1 || got[0].Status != tc.status || tc.input[got[0].Start:got[0].End] != tc.original {
			t.Errorf("%q: %v", tc.input, got)
		}
	}
	s := "♥\uFE0F葛\U000E0100\U000E0101"
	if got := slices.Collect(Variations(s)); !slices.Equal(got, []Variation{{6, 13, Registered}, {13, 17, Misplaced}}) {
		t.Fatalf("repeated selector: %v", got)
	}
}

func FuzzGrapheme(f *testing.F) {
	for _, s := range []string{"", "か\u3099葛\U000E0100", "👩‍🔬", "🇯🇵🇨🇦", "क्\u200Dष", "\r\n", "\U000E01EF"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		end := 0
		valid := utf8.ValidString(s)
		for a, b := range Clusters(s) {
			if a != end || a >= b || b > len(s) || (valid && !utf8.ValidString(s[a:b])) {
				t.Fatalf("invalid interval [%d,%d)", a, b)
			}
			end = b
		}
		if end != len(s) {
			t.Fatalf("lost suffix at %d", end)
		}
		prevEnd := 0
		for item := range Variations(s) {
			if item.Start < prevEnd || item.End > len(s) || item.Start >= item.End {
				t.Fatalf("invalid variation %v", item)
			}
			raw := s[item.Start:item.End]
			r, _ := utf8.DecodeLastRuneInString(raw)
			if r < 0xE0100 || r > 0xE01EF || (utf8.RuneCountInString(raw) == 1) != (item.Status == Misplaced) {
				t.Fatalf("invalid variation %v %q", item, raw)
			}
			prevEnd = item.End
		}
	})
}

func TestIsIdeograph(t *testing.T) {
	for _, r := range []rune{'葛', 0x2EBF0, 0x323B0, 0x33479, 0xF900, 0x2F800} {
		if !IsIdeograph(r) {
			t.Errorf("%U: expected Han", r)
		}
	}
	for _, r := range []rune{'A', 0x2EE5E, 0x3347A, 0x17000, 0x1B170, -1} {
		if IsIdeograph(r) {
			t.Errorf("%U: unexpected Han", r)
		}
	}
}
