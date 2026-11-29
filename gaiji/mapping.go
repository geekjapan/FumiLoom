package gaiji

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/geekjapan/FumiLoom/internal/contextio"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrInvalidMap = errors.New("invalid gaiji map")

// Mapping is immutable after loading. Its zero value contains no entries.
type Mapping struct {
	entries    map[string]string
	provenance string
}

func coordinateKey(p, r, c int) string { return fmt.Sprintf("jis:%d-%d-%d", p, r, c) }

func label(s string) bool {
	return s != "" && len(s) <= 256 && s == strings.TrimSpace(s) && utf8.ValidString(s) &&
		strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == 0xfffe || r == 0xffff }) < 0
}

// Load reads a versioned UTF-8 TSV from a caller-authorized stream.
func Load(ctx context.Context, r io.Reader) (*Mapping, error) {
	const maxBytes = 1 << 20
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r == nil {
		return nil, fmt.Errorf("%w: missing gaiji map", ErrInvalidMap)
	}
	limited := &io.LimitedReader{R: contextio.Reader(ctx, r), N: maxBytes + 1}
	hash := sha256.New()
	s := bufio.NewScanner(io.TeeReader(limited, hash))
	s.Buffer(make([]byte, 1024), 4096)
	m := &Mapping{entries: make(map[string]string)}
	line := 0
	for s.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if limited.N == 0 {
			return nil, fmt.Errorf("%w: gaiji map exceeds 1 MiB", ErrInvalidMap)
		}
		line++
		f := strings.Split(s.Text(), "\t")
		if line == 1 {
			if len(f) != 4 || f[0] != "fumiloom-gaiji-v1" || !label(f[1]) || !label(f[2]) || !label(f[3]) {
				return nil, fmt.Errorf("%w: invalid gaiji map provenance header", ErrInvalidMap)
			}
			m.provenance = strings.Join(f[1:], " / ")
			continue
		}
		if len(f) != 2 || line > 8193 {
			return nil, fmt.Errorf("%w: invalid gaiji map row %d", ErrInvalidMap, line)
		}
		key := f[0]
		if code, ok := strings.CutPrefix(key, "jis:"); ok {
			p, r, c := cell(code)
			if p == 0 {
				return nil, fmt.Errorf("%w: invalid gaiji coordinate at row %d", ErrInvalidMap, line)
			}
			key = coordinateKey(p, r, c)
		} else if name, ok := strings.CutPrefix(key, "name:"); !ok || !label(name) {
			return nil, fmt.Errorf("%w: invalid gaiji key at row %d", ErrInvalidMap, line)
		}
		if _, ok := m.entries[key]; ok {
			return nil, fmt.Errorf("%w: duplicate gaiji key at row %d", ErrInvalidMap, line)
		}
		codes := strings.Split(f[1], " ")
		if len(codes) > 16 {
			return nil, fmt.Errorf("%w: gaiji sequence exceeds 16 scalars at row %d", ErrInvalidMap, line)
		}
		var value strings.Builder
		for _, code := range codes {
			ch := scalar(code)
			if ch == "" {
				return nil, fmt.Errorf("%w: invalid gaiji scalar at row %d", ErrInvalidMap, line)
			}
			value.WriteString(ch)
		}
		m.entries[key] = value.String()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, fmt.Errorf("%w: row exceeds scanner limit", ErrInvalidMap)
		}
		return nil, err
	}
	if line == 0 {
		return nil, fmt.Errorf("%w: missing gaiji map header", ErrInvalidMap)
	}
	m.provenance += fmt.Sprintf(" / sha256:%x", hash.Sum(nil))
	return m, nil
}
