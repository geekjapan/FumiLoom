// Package gaiji interprets explicit external-character references offline.
package gaiji

import (
	"context"
	"errors"
	"iter"
	"regexp"
	"strconv"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/decode"
	"github.com/geekjapan/FumiLoom/internal/grapheme"
)

var sourceLocation = regexp.MustCompile("^[0-9]+-(本文|脚注)-[0-9]+$")
var point = regexp.MustCompile("^U[+]([0-9a-fA-F]{4,6})$")
var coordinate = regexp.MustCompile("^([12])-([0-9]{1,2})-([0-9]{1,2})$")

// Japanese commas inside a quoted description are part of its name.
func fields(body string) iter.Seq[string] {
	return func(yield func(string) bool) {
		start, depth := 0, 0
		for i, r := range body {
			switch r {
			case '「':
				depth++
			case '」':
				if depth > 0 {
					depth--
				}
			case '、':
				if depth == 0 {
					if !yield(body[start:i]) {
						return
					}
					start = i + len("、")
				}
			}
		}
		yield(body[start:])
	}
}

// Parse keeps the whole note and separates its description from code fields.
func Parse(body, raw string) *document.Gaiji {
	g := &document.Gaiji{Raw: raw, Status: "unresolved"}
	var codes strings.Builder
	first := true
	for field := range fields(body) {
		field = strings.TrimSpace(field)
		code := field
		level := false
		for _, prefix := range []string{"第3水準", "第4水準", "第３水準", "第４水準"} {
			if tail, ok := strings.CutPrefix(field, prefix); ok {
				level = true
				code = tail
				if (strings.ContainsAny(prefix, "3３") && !strings.HasPrefix(tail, "1-")) ||
					(strings.ContainsAny(prefix, "4４") && !strings.HasPrefix(tail, "2-")) {
					code = field // Keep inconsistent level/plane pairs for the invalid diagnostic.
				}
				break
			}
		}
		if strings.HasPrefix(code, "U+") || level ||
			(len(field) > 0 && field[0] >= '0' && field[0] <= '9' && strings.Count(field, "-") == 2 && !strings.ContainsAny(field, "上中下一二三四五六七八九十") && !sourceLocation.MatchString(field)) {
			if codes.Len() > 0 {
				codes.WriteString("、")
			}
			codes.WriteString(code)
		} else if first {
			g.Description = field
		}
		first = false
	}
	g.Code = codes.String()
	return g
}

func scalar(code string) string {
	m := point.FindStringSubmatch(code)
	if m == nil {
		return ""
	}
	n, _ := strconv.ParseUint(m[1], 16, 32)
	r := rune(n)
	if !document.ValidRune(r) || r < ' ' {
		return ""
	}
	return string(r)
}

func cell(code string) (plane, row, column int) {
	m := coordinate.FindStringSubmatch(code)
	if m == nil {
		return
	}
	row, _ = strconv.Atoi(m[2])
	column, _ = strconv.Atoi(m[3])
	if row < 1 || row > 94 || column < 1 || column > 94 {
		return 0, 0, 0
	}
	plane, _ = strconv.Atoi(m[1])
	return
}

func (m *Mapping) resolve(g *document.Gaiji) {
	g.Status, g.Value, g.Provenance = "unresolved", "", ""
	if strings.Contains(g.Code, "、") {
		g.Status = "ambiguous"
		return
	}
	key := "name:" + g.Description
	if g.Code != "" {
		if strings.HasPrefix(g.Code, "U+") {
			g.Value = scalar(g.Code)
			if g.Value == "" {
				g.Status = "invalid"
				return
			}
			g.Status, g.Provenance = "resolved", "Unicode notation"
			return
		}
		p, r, c := cell(g.Code)
		if p == 0 {
			g.Status = "invalid"
			return
		}
		key = coordinateKey(p, r, c)
		if p == 1 {
			if ch := decode.Common0213Kanji(r, c); ch != 0 {
				g.Value, g.Status, g.Provenance = string(ch), "resolved", "JIS X 0213:2004 / Unicode SHIFTJIS.TXT v2.0"
			}
		}
	}
	if m != nil {
		if v, ok := m.entries[key]; ok {
			if g.Value != "" && g.Value != v {
				g.Status, g.Value, g.Provenance = "ambiguous", "", ""
				return
			}
			g.Value, g.Status, g.Provenance = v, "resolved", m.provenance
		}
	}
}

// Resolve applies the policy to every gaiji in a validated document.
func Resolve(ctx context.Context, d *document.Document, mapping *Mapping, policy string) ([]document.Diagnostic, error) {
	if !ValidPolicy(policy) {
		return nil, errors.New("invalid gaiji policy")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := d.ValidateContext(ctx); err != nil {
		return nil, err
	}
	var ds []document.Diagnostic
	var visit func([]document.Inline, string) error
	visit = func(nodes []document.Inline, source string) error {
		for i := range nodes {
			if err := ctx.Err(); err != nil {
				return err
			}
			in := &nodes[i]
			if g := in.Gaiji; g != nil && g.Status != "image" {
				mapping.resolve(g)
				switch g.Status {
				case "resolved":
					if policy == "preserve" {
						g.Status, g.Value, g.Provenance = "preserved", "", ""
					} else {
						for variation := range grapheme.Variations(g.Value) {
							if variation.Status != grapheme.Registered {
								ds = append(ds, document.Diagnostic{Code: "ivs-" + variation.Status, Severity: "warning", Message: "external character variation selector is " + variation.Status, Span: in.Span, Source: source})
							}
						}
					}
				default:
					ds = append(ds, document.Diagnostic{Code: "gaiji-" + g.Status, Severity: "warning", Message: "external character is " + g.Status, Span: in.Span, Source: source})
				}
			}
			if len(in.Children) != 0 {
				if err := visit(in.Children, source); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for i := range d.Blocks {
		source := d.Blocks[i].Source
		if source == "" {
			source = d.Source
		}
		for b := range document.WalkBlocks(d.Blocks[i : i+1]) {
			if err := visit(b.Inlines, source); err != nil {
				return ds, err
			}
		}
	}
	return ds, nil
}

// ValidPolicy reports whether policy names a supported conversion policy.
func ValidPolicy(policy string) bool {
	return policy == "" || policy == "resolve" || policy == "preserve"
}
