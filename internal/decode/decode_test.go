package decode

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
)

func TestEncodingAndOffsets(t *testing.T) {
	for _, tc := range []struct {
		name, raw, text string
		offsets         []int
	}{
		{"utf-8", "\ufeff星\r\n\ufffd", "星\r\n\ufffd", []int{3, 6, 7, 8, 11}},
		{"shift_jis", "a\x82\xa0\r\n\xb1\r\x81\x60\n", "aあ\r\nｱ\r〜\n", []int{0, 1, 3, 4, 5, 6, 7, 9, 10}},
		{"cp932", "a\x82\xa0\r\n\xb1\r\x81\x60\n", "aあ\r\nｱ\r～\n", []int{0, 1, 3, 4, 5, 6, 7, 9, 10}},
		{"shift_jis", "\\~\x81\x61\x81\x7c", "¥‾‖−", []int{0, 1, 2, 4, 6}},
		{"cp932", "\\~\x81\x61\x81\x7c\x87\x40", "\\~∥－①", []int{0, 1, 2, 4, 6, 8}},
		{"cp932", "\x80\xa0\xfd\xfe\xff\xf0\x40\xf9\xfc\xfc\x4b", "\u0080\uf8f0\uf8f1\uf8f2\uf8f3\ue000\ue757黑", []int{0, 1, 2, 3, 4, 5, 7, 9, 11}},
		{"", "\ufeff", "", []int{3}},
	} {
		src, ds, err := Read(t.Context(), iotest.OneByteReader(strings.NewReader(tc.raw)), tc.name)
		if err != nil || len(ds) != 0 || src.Text != tc.text {
			t.Fatalf("%s: %q %v %v", tc.name, src.Text, ds, err)
		}
		i := 0
		for at := range src.Text {
			if got := src.Offset(at); got != tc.offsets[i] {
				t.Fatalf("%s: Offset(%d) = %d, want %d", tc.name, at, got, tc.offsets[i])
			}
			i++
		}
		if src.Offset(len(src.Text)) != tc.offsets[i] {
			t.Fatal(tc.name, "EOF")
		}
	}
}

func TestInvalidEncoding(t *testing.T) {
	for _, tc := range []struct {
		name, raw, code string
		start, end      int
	}{
		{"utf-8", "\ufeffあ\xe3\x81", "truncated-encoding", 6, 8},
		{"utf-8", "a\xed\xa0\x80", "invalid-encoding", 1, 2},
		{"utf-8", "\xc0\xaf", "invalid-encoding", 0, 1},
		{"shift_jis", "\x82\xa0\r\n\x87\x40", "undefined-encoding", 4, 6},
		{"shift_jis", "x\xff", "invalid-encoding", 1, 2},
		{"shift_jis", "\x81\xad", "undefined-encoding", 0, 2},
		{"cp932", "\x81\xad", "undefined-encoding", 0, 2},
		{"cp932", "\x81\x7f", "invalid-encoding", 0, 2},
		{"cp932", "a\x81", "truncated-encoding", 1, 2},
	} {
		s, d, err := Read(t.Context(), strings.NewReader(tc.raw), tc.name)
		if !errors.Is(err, document.ErrInvalid) || s.Text != "" || len(d) != 1 || d[0].Severity != "error" || d[0].Code != tc.code || d[0].Span != (document.Span{Start: tc.start, End: tc.end}) {
			t.Fatalf("%s %x: %v %v", tc.name, tc.raw, d, err)
		}
	}
}

func TestSizeLimits(t *testing.T) {
	for _, tc := range []struct {
		input, encoding, code string
		start                 int
	}{
		{strings.Repeat("a", document.MaxBytes+1), "utf-8", "input-size-limit", document.MaxBytes},
		{strings.Repeat("\xb1", document.MaxBytes/3+1), "cp932", "decoded-size-limit", document.MaxBytes / 3},
	} {
		_, ds, err := Read(t.Context(), strings.NewReader(tc.input), tc.encoding)
		if !errors.Is(err, document.ErrInvalid) || len(ds) != 1 || ds[0].Code != tc.code || ds[0].Span.Start != tc.start {
			t.Fatal(ds, err)
		}
	}
}

func FuzzDecode(f *testing.F) {
	for _, b := range []string{"", "\ufeff\ufffd\r\n", "\x82\xa0\xb2\r", "\x81\xad", "\xf9\xfc", "\x81", "\xe0\x80"} {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b string) {
		for _, name := range []string{"utf-8", "shift_jis", "cp932"} {
			s, d, err := Read(context.Background(), strings.NewReader(b), name)
			if err != nil {
				if !errors.Is(err, document.ErrInvalid) || len(d) != 1 || d[0].Span.Start < 0 || d[0].Span.Start >= d[0].Span.End || d[0].Span.End > len(b) {
					t.Fatal(err, d)
				}
				continue
			}
			if !utf8.ValidString(s.Text) || s.Offset(len(s.Text)) != len(b) {
				t.Fatal(s)
			}
			for at, r := range s.Text {
				start, end := s.Offset(at), s.Offset(at+utf8.RuneLen(r))
				if start < 0 || end <= start || end > len(b) {
					t.Fatal(start, end)
				}
				if name == "utf-8" {
					if b[start:end] != string(r) {
						t.Fatal(start, end, r)
					}
				} else {
					got, n, code := legacyRune([]byte(b[start:end]), name == "cp932")
					if got != r || n != end-start || code != "" {
						t.Fatal(start, end, r, got, code)
					}
				}
			}
		}
	})
}
