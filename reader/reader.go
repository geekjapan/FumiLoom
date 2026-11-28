// Package reader parses bounded manuscripts into the document IR.
package reader

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/decode"
)

// Read parses UTF-8 and retains recoverable syntax problems as literal nodes with warnings.
func Read(ctx context.Context, r io.Reader, format string) (*document.Document, []document.Diagnostic, error) {
	return ReadEncoded(ctx, r, format, "utf-8")
}

// ReadEncoded parses the specified encoding and reports spans in the original input.
func ReadEncoded(ctx context.Context, r io.Reader, format, encoding string) (*document.Document, []document.Diagnostic, error) {
	if format != "plaintext" && format != "aozora" {
		return nil, nil, fmt.Errorf("%w: unsupported input format", document.ErrInvalid)
	}
	src, ds, err := decode.Read(ctx, r, encoding)
	if err != nil {
		return nil, ds, err
	}
	d := &document.Document{SchemaVersion: document.SchemaVersion, Metadata: document.Metadata{Title: "Untitled", Language: "ja"}, Blocks: []document.Block{}}
	p := parser{source: src, warnings: ds}
	at, literalEnd, headerDS, err := readMetadata(ctx, src.Text, 0, d)
	for _, diag := range headerDS {
		diag.Span = p.span(diag.Span.Start, diag.Span.End)
		p.warnings = append(p.warnings, diag)
	}
	if err != nil {
		return nil, p.warnings, err
	}
	var plan publishingPlan
	var layout document.BlockLayout
	resourceIndex := map[string]int{}
	if format == "aozora" {
		plan, err = p.planPublishing(ctx, max(at, literalEnd))
		if err != nil {
			return nil, p.warnings, err
		}
	}
	for at < len(src.Text) {
		if err := ctx.Err(); err != nil {
			return nil, p.warnings, err
		}
		if err := p.count(at, at); err != nil {
			return nil, p.warnings, err
		}
		end, next := lineBounds(src.Text, at)
		line := src.Text[at:end]
		b := document.Block{Type: "paragraph", Span: p.span(at, end), Inlines: []document.Inline{}}
		if format == "aozora" && at >= literalEnd {
			if change, ok := plan.scopes[at]; ok {
				change.apply(&layout)
				at = next
				continue
			}
			if kind := plan.breaks[at]; kind != "" {
				b.Type, b.BreakKind = "boundary", kind
				d.Blocks = append(d.Blocks, b)
				at = next
				continue
			}
			effective := layout
			change, prefix := lineLayout(line)
			if prefix != 0 {
				change.apply(&effective)
			}
			if effective != (document.BlockLayout{}) {
				b.Layout = &effective
			}
			level := multiOpenLevel(line)
			closeAt, closeEnd, afterClose := 0, 0, 0
			if level != 0 {
				closeAt, closeEnd, afterClose, err = multiClose(ctx, src.Text, next, level)
				if err != nil {
					return nil, p.warnings, err
				}
			}
			if afterClose != 0 {
				b.Type, b.Level, b.Span = "heading", level, p.span(at, closeEnd)
				for bodyAt := next; bodyAt < closeAt; {
					bodyEnd, bodyNext := lineBounds(src.Text, bodyAt)
					if err = p.parseLine(ctx, &b, src.Text[bodyAt:bodyEnd], bodyAt); err != nil {
						return nil, p.warnings, err
					}
					if bodyNext < closeAt {
						if err = p.count(bodyEnd, bodyNext); err != nil {
							return nil, p.warnings, err
						}
						b.Inlines = append(b.Inlines, document.Inline{Type: "break", Text: "\n", Span: p.span(bodyEnd, bodyNext)})
					}
					bodyAt = bodyNext
				}
				next = afterClose
			} else if err = p.parseBlockLine(ctx, &b, line[prefix:], at+prefix); err != nil {
				return nil, p.warnings, err
			}
			if err = p.parsePublishingInline(ctx, d, &b, resourceIndex); err != nil {
				return nil, p.warnings, err
			}
		} else if line != "" {
			if err := p.count(at, end); err != nil {
				return nil, p.warnings, err
			}
			b.Inlines = append(b.Inlines, document.Inline{Type: "text", Text: line, Span: b.Span})
		}
		d.Blocks = append(d.Blocks, b)
		at = next
	}
	for at, r := range src.Text {
		if !document.ValidRune(r) {
			span := p.span(at, at+utf8.RuneLen(r))
			// Parsing may have reached later lines before character validation.
			p.warnings = slices.DeleteFunc(p.warnings, func(d document.Diagnostic) bool { return d.Span.Start > span.Start })
			p.warnings = append(p.warnings, document.Diagnostic{Code: "invalid-character", Severity: "error", Message: "character outside XML character range", Span: span})
			return nil, p.warnings, fmt.Errorf("%w: invalid character at byte %d", document.ErrInvalid, span.Start)
		}
	}
	if err := d.Validate(); err != nil {
		return nil, p.warnings, err
	}
	if err := ctx.Err(); err != nil {
		return nil, p.warnings, err
	}
	return d, p.warnings, nil
}

func lineBounds(s string, at int) (end, next int) {
	i := strings.IndexAny(s[at:], "\r\n")
	if i < 0 {
		return len(s), len(s)
	}
	end = at + i
	next = end + 1
	if strings.HasPrefix(s[end:], "\r\n") {
		next++
	}
	return
}

var headingNames = [...]string{"大見出し", "中見出し", "小見出し"}

func multiOpenLevel(line string) int {
	for i, name := range headingNames {
		if line == "［＃ここから"+name+"］" {
			return i + 1
		}
	}
	return 0
}

// Stop at the first heading boundary so unmatched starts never rescan the same tail.
func multiClose(ctx context.Context, s string, at, level int) (start, end, next int, err error) {
	closeMarker := "［＃ここで" + headingNames[level-1] + "終わり］"
	hasText := false
	for at < len(s) {
		if err = ctx.Err(); err != nil {
			return
		}
		end, next = lineBounds(s, at)
		line := s[at:end]
		if line == closeMarker && hasText {
			return at, end, next, nil
		}
		if scopeChange(line).kind != "" || breakKind(line) != "" || containsHeadingMarker(line) {
			break
		}
		hasText = hasText || line != ""
		at = next
	}
	return 0, 0, 0, nil
}

func containsHeadingMarker(s string) bool {
	for {
		start := strings.Index(s, "［＃")
		if start < 0 {
			return false
		}
		s = s[start+len("［＃"):]
		end := strings.Index(s, "］")
		if end < 0 {
			return true
		}
		if strings.Contains(s[:end], "見出し") {
			return true
		}
		s = s[end+len("］"):]
	}
}

func (p *parser) parseBlockLine(ctx context.Context, b *document.Block, line string, at int) error {
	for i, name := range headingNames {
		open, close := "［＃"+name+"］", "［＃"+name+"終わり］"
		if body, ok := strings.CutPrefix(line, open); ok {
			if body, ok = strings.CutSuffix(body, close); ok && body != "" && !containsHeadingMarker(body) {
				b.Type, b.Level = "heading", i+1
				return p.parseLine(ctx, b, body, at+len(open))
			}
		}
		const prefix = "［＃「"
		suffix := "」は" + name + "］"
		if annotated, ok := strings.CutSuffix(line, suffix); ok {
			pos := strings.LastIndex(annotated, prefix)
			if pos > 0 {
				if err := p.parseLine(ctx, b, line[:pos], at); err != nil {
					return err
				}
				target := annotated[pos+len(prefix):]
				for _, node := range b.Inlines {
					var ok bool
					target, ok = strings.CutPrefix(target, node.Text)
					if !ok || node.Type == "unknown" {
						return p.parseLine(ctx, b, line[pos:], at+pos)
					}
				}
				if target == "" {
					b.Type, b.Level = "heading", i+1
					return nil
				}
				return p.parseLine(ctx, b, line[pos:], at+pos)
			}
		}
	}
	return p.parseLine(ctx, b, line, at)
}

type parser struct {
	source   decode.Source
	nodes    int
	warnings []document.Diagnostic
}

func (p *parser) span(start, end int) document.Span {
	return document.Span{Start: p.source.Offset(start), End: p.source.Offset(end)}
}

func (p *parser) count(start, end int) error {
	if p.nodes >= document.MaxNodes {
		p.warnings = append(p.warnings, document.Diagnostic{Code: "node-limit", Severity: "error", Message: "document exceeds node limit", Span: p.span(start, end)})
		return fmt.Errorf("%w: node limit", document.ErrInvalid)
	}
	p.nodes++
	return nil
}

// marker returns the next active delimiter, ignoring ordinary fullwidth brackets.
func marker(s string) int {
	for i, r := range s {
		switch r {
		case '｜', '《', '》':
			return i
		case '［':
			if strings.HasPrefix(s[i:], "［＃") {
				return i
			}
		}
	}
	return len(s)
}

// reading scans one bracketed reading, consuming malformed nesting literally.
func reading(s string) (end int, value string) {
	depth := 1
	valid := true
	for i, r := range s {
		switch r {
		case '《':
			depth++
			valid = false
		case '｜':
			valid = false
		case '［':
			if strings.HasPrefix(s[i:], "［＃") {
				valid = false
			}
		case '》':
			depth--
			if depth == 0 {
				if valid {
					value = s[:i]
				}
				return i + len("》"), value
			}
		}
	}
	return len(s), ""
}

// implicitBase finds the final homogeneous script run before a reading.
func implicitBase(s string) int {
	start := 0
	var group *unicode.RangeTable
	for i, r := range s {
		var current *unicode.RangeTable
		switch {
		case unicode.Is(unicode.Han, r) || strings.ContainsRune("仝々〆〇ヶ", r):
			current = unicode.Han
		case unicode.Is(unicode.Hiragana, r):
			current = unicode.Hiragana
		case unicode.Is(unicode.Katakana, r):
			current = unicode.Katakana
		case strings.ContainsRune("ーｰ\u3099\u309a\u309b\u309cﾞﾟ", r):
			if group == unicode.Hiragana || group == unicode.Katakana {
				current = group
			}
		case unicode.IsLetter(r) && unicode.Is(unicode.Latin, r):
			current = unicode.Latin
		case group == unicode.Latin && unicode.Is(unicode.Inherited, r) && unicode.IsMark(r):
			current = group
		}
		if current != group {
			start = i
			group = current
		}
	}
	if group == nil {
		return len(s)
	}
	return start
}

func (p *parser) parseLine(ctx context.Context, b *document.Block, line string, offset int) error {
	for len(line) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := marker(line)
		node := document.Inline{Type: "text", Text: line[:n]}
		var code, msg string
		if n > 0 && strings.HasPrefix(line[n:], "《") {
			base := implicitBase(line[:n])
			if base > 0 && base < n {
				n = base
				node.Text = line[:n]
			} else if base == 0 {
				readingStart := n + len("《")
				size, value := reading(line[readingStart:])
				n = readingStart + size
				if value != "" {
					node.Type, node.Reading = "ruby", value
				} else {
					node.Type = "unknown"
					code, msg = "malformed-ruby", "invalid implicit ruby"
				}
			}
		}
		if n == 0 {
			node.Type = "unknown"
			switch {
			case strings.HasPrefix(line, "［＃"):
				n = len(line)
				if close := strings.Index(line, "］"); close >= 0 {
					n = close + len("］")
					code, msg = "unknown-annotation", "unsupported annotation"
				} else {
					code, msg = "malformed-annotation", "unclosed annotation"
				}
			case strings.HasPrefix(line, "｜"):
				baseStart := len("｜")
				n = baseStart + marker(line[baseStart:])
				code, msg = "malformed-ruby", "invalid explicit ruby"
				if strings.HasPrefix(line[n:], "《") {
					base := line[baseStart:n]
					readingStart := n + len("《")
					size, value := reading(line[readingStart:])
					n = readingStart + size
					if base != "" && value != "" {
						node.Type, node.Text, node.Reading = "ruby", base, value
						code = ""
					}
				}
			case strings.HasPrefix(line, "《"):
				size, value := reading(line[len("《"):])
				n = len("《") + size
				code, msg = "malformed-ruby", "invalid reading without a base"
				if value != "" {
					code, msg = "unsupported-ruby", "reading without an eligible base"
				}
			default:
				n = len("》")
				code, msg = "malformed-ruby", "unexpected ruby terminator"
			}
		}
		if err := p.count(offset, offset+n); err != nil {
			return err
		}
		node.Span = p.span(offset, offset+n)
		if code != "" {
			node.Text = line[:n]
			p.warnings = append(p.warnings, document.Diagnostic{Code: code, Severity: "warning", Message: msg, Span: node.Span})
		}
		b.Inlines = append(b.Inlines, node)
		line = line[n:]
		offset += n
	}
	return nil
}
