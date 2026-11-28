// Package decode validates manuscript encodings and preserves original byte offsets.
package decode

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
)

//go:embed shift_jis.bin
var shiftJIS string

//go:embed cp932.bin
var windows932 string

type Source struct {
	Text    string
	bom     int
	offsets []uint32
}

// Offset maps a decoded UTF-8 rune boundary, including EOF, to an input byte boundary.
func (s Source) Offset(decodedByte int) int {
	if s.offsets == nil {
		return decodedByte + s.bom
	}
	return int(s.offsets[decodedByte])
}

func ValidEncoding(name string) bool {
	return name == "" || name == "utf-8" || name == "shift_jis" || name == "cp932"
}

func failure(code, message string, start, end int) (Source, []document.Diagnostic, error) {
	diagnostic := document.Diagnostic{Code: code, Severity: "error", Message: message, Span: document.Span{Start: start, End: end}}
	return Source{}, []document.Diagnostic{diagnostic}, fmt.Errorf("%w: %s [%d,%d)", document.ErrInvalid, message, start, end)
}

func Read(ctx context.Context, r io.Reader, encoding string) (Source, []document.Diagnostic, error) {
	if !ValidEncoding(encoding) || r == nil {
		return Source{}, nil, fmt.Errorf("%w: missing input or unsupported encoding", document.ErrInvalid)
	}
	var buf [32 * 1024]byte
	var input []byte
	emptyReads := 0
	for {
		if err := ctx.Err(); err != nil {
			return Source{}, nil, err
		}
		p := buf[:min(len(buf), document.MaxBytes-len(input)+1)]
		n, err := r.Read(p)
		if n < 0 || n > len(p) {
			return Source{}, nil, errors.New("invalid input reader byte count")
		}
		if n > document.MaxBytes-len(input) {
			return failure("input-size-limit", "input exceeds byte limit", document.MaxBytes, document.MaxBytes+1)
		}
		input = append(input, p[:n]...)
		if err == io.EOF {
			break
		}
		if err != nil {
			return Source{}, nil, err
		}
		if n == 0 {
			emptyReads++
			if emptyReads >= 100 {
				return Source{}, nil, io.ErrNoProgress
			}
		} else {
			emptyReads = 0
		}
	}
	if err := ctx.Err(); err != nil {
		return Source{}, nil, err
	}
	if encoding == "" || encoding == "utf-8" {
		if !utf8.Valid(input) {
			for at := 0; at < len(input); {
				if err := ctx.Err(); err != nil {
					return Source{}, nil, err
				}
				r, n := utf8.DecodeRune(input[at:])
				if r == utf8.RuneError && n == 1 {
					if !utf8.FullRune(input[at:]) {
						return failure("truncated-encoding", "truncated UTF-8 character", at, len(input))
					}
					return failure("invalid-encoding", "invalid UTF-8 byte sequence", at, at+1)
				}
				at += n
			}
		}
		text := string(input)
		body := strings.TrimPrefix(text, "\ufeff")
		return Source{Text: body, bom: len(text) - len(body)}, nil, nil
	}
	var body strings.Builder
	offsets := make([]uint32, 0, len(input)+1)
	for at := 0; at < len(input); {
		if err := ctx.Err(); err != nil {
			return Source{}, nil, err
		}
		r, n, code := legacyRune(input[at:], encoding == "cp932")
		if code != "" {
			return failure(code, code+" in "+encoding, at, at+n)
		}
		width := utf8.RuneLen(r)
		if width > document.MaxBytes-body.Len() {
			return failure("decoded-size-limit", "decoded text exceeds byte limit", at, at+n)
		}
		body.WriteRune(r)
		for range width {
			offsets = append(offsets, uint32(at))
		}
		at += n
	}
	return Source{Text: body.String(), offsets: append(offsets, uint32(len(input)))}, nil, nil
}

func legacyRune(p []byte, windows bool) (rune, int, string) {
	b := p[0]
	switch {
	case b <= 0x7f:
		if !windows {
			switch b {
			case 0x5c:
				return '¥', 1, ""
			case 0x7e:
				return '‾', 1, ""
			}
		}
		return rune(b), 1, ""
	case b >= 0xa1 && b <= 0xdf:
		return 0xff61 + rune(b-0xa1), 1, ""
	case windows && b == 0x80:
		return 0x80, 1, ""
	case windows && b == 0xa0:
		return 0xf8f0, 1, ""
	case windows && b >= 0xfd:
		return 0xf8f1 + rune(b-0xfd), 1, ""
	case b < 0x81 || (b > 0x9f && b < 0xe0) || b > 0xfc:
		return 0, 1, "invalid-encoding"
	}
	if len(p) < 2 {
		return 0, 1, "truncated-encoding"
	}
	t := p[1]
	if t < 0x40 || t == 0x7f || t > 0xfc {
		return 0, 2, "invalid-encoding"
	}
	column := int(t) - 0x40
	if t > 0x7f {
		column--
	}
	row := int(b) - 0x81
	if b >= 0xe0 {
		row = int(b) - 0xe0 + 31
	}
	const columns = 188
	table := shiftJIS
	if windows {
		if b >= 0xf0 && b <= 0xf9 {
			return 0xe000 + rune(int(b-0xf0)*columns+column), 2, ""
		}
		table = windows932
	}
	i := (row*columns + column) * 2
	r := rune(table[i])<<8 | rune(table[i+1])
	if r == 0 {
		return 0, 2, "undefined-encoding"
	}
	return r, 2, ""
}

// Common0213Kanji returns plane 1 kanji whose X 0208 mappings were verified
// against X 0213:2004. Two consecutive ku occupy one row of shift_jis.bin.
func Common0213Kanji(row, cell int) rune {
	if row < 16 || row > 84 || cell < 1 || cell > 94 {
		return 0
	}
	i := ((row-1)*94 + cell - 1) * 2
	return rune(shiftJIS[i])<<8 | rune(shiftJIS[i+1])
}
