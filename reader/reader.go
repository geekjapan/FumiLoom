// Package reader parses bounded manuscripts into the document IR.
package reader

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/decode"
	"github.com/geekjapan/FumiLoom/internal/grapheme"
)

// Read parses UTF-8 and retains recoverable syntax problems as literal nodes with warnings.
func Read(ctx context.Context, r io.Reader, format string) (*document.Document, []document.Diagnostic, error) {
	return ReadEncoded(ctx, r, format, "utf-8")
}

// ReadEncoded parses the specified encoding and reports spans in the original input.
func ReadEncoded(ctx context.Context, r io.Reader, format, encoding string) (*document.Document, []document.Diagnostic, error) {
	switch format {
	case "markdown":
		return ReadMarkdown(ctx, r, encoding)
	case "html", "xhtml":
		return ReadMarkup(ctx, r, format, encoding)
	case "json":
		if encoding != "" && encoding != "utf-8" {
			return nil, nil, fmt.Errorf("%w: JSON requires UTF-8", document.ErrInvalid)
		}
		return ReadJSON(ctx, r)
	case "plaintext", "aozora":
		return readText(ctx, r, format, encoding, false)
	default:
		return nil, nil, fmt.Errorf("%w: unsupported input format", document.ErrInvalid)
	}
}

// ReadWebNovel parses Aozora text with the optional Web novel annotations.
func ReadWebNovel(ctx context.Context, r io.Reader, encoding string) (*document.Document, []document.Diagnostic, error) {
	return readText(ctx, r, "aozora", encoding, true)
}

func readText(ctx context.Context, r io.Reader, format, encoding string, webNovel bool) (*document.Document, []document.Diagnostic, error) {
	src, ds, err := decode.Read(ctx, r, encoding)
	if err != nil {
		return nil, ds, err
	}
	d := &document.Document{SchemaVersion: "0.3", Metadata: document.Metadata{Title: "Untitled", Language: "ja"}, Blocks: []document.Block{}}
	p := parser{source: src, warnings: ds, webNovel: webNovel}
	at, literalEnd, headerDS, err := readMetadata(ctx, src.Text, 0, d)
	for _, diag := range headerDS {
		diag.Span = p.span(diag.Span.Start, diag.Span.End)
		p.warnings = append(p.warnings, diag)
	}
	if err != nil {
		return nil, p.warnings, err
	}
	parseErr := p.readBlocks(ctx, d, format, at, literalEnd)
	if webNovel {
		if err := p.webNovelBlocks(ctx, d); err != nil {
			return nil, p.warnings, err
		}
	}
	if parseErr != nil {
		return nil, p.warnings, parseErr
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
	newWarnings := false
	for v := range grapheme.Variations(src.Text) {
		d.SchemaVersion = "0.4"
		if v.Status == grapheme.Registered {
			continue
		}
		if err := p.count(v.Start, v.End); err != nil {
			return nil, p.warnings, err
		}
		p.warnings = append(p.warnings, document.Diagnostic{Code: "ivs-" + v.Status, Severity: "warning", Message: "ideographic variation selector is " + v.Status, Span: p.span(v.Start, v.End)})
		newWarnings = true
	}
	if newWarnings {
		slices.SortStableFunc(p.warnings, func(a, b document.Diagnostic) int { return cmp.Compare(a.Span.Start, b.Span.Start) })
	}

	if webNovel {
		d.SchemaVersion = document.SchemaVersion
	}
	if err := d.ValidateContext(ctx); err != nil {
		return nil, p.warnings, err
	}
	if err := ctx.Err(); err != nil {
		return nil, p.warnings, err
	}
	return d, p.warnings, nil
}

func (p *parser) readBlocks(ctx context.Context, d *document.Document, format string, at, literalEnd int) error {
	src := p.source
	var err error
	var plan publishingPlan
	var layout document.BlockLayout
	resourceIndex := map[string]int{}
	if format == "aozora" {
		plan, err = p.planPublishing(ctx, max(at, literalEnd))
		if err != nil {
			return err
		}
	}
	for at < len(src.Text) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := p.count(at, at); err != nil {
			return err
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
					return err
				}
			}
			if afterClose != 0 {
				b.Type, b.Level, b.Span = "heading", level, p.span(at, closeEnd)
				for bodyAt := next; bodyAt < closeAt; {
					bodyEnd, bodyNext := lineBounds(src.Text, bodyAt)
					if err = p.parseLine(ctx, &b, src.Text[bodyAt:bodyEnd], bodyAt); err != nil {
						return err
					}
					if bodyNext < closeAt {
						if err = p.count(bodyEnd, bodyNext); err != nil {
							return err
						}
						b.Inlines = append(b.Inlines, document.Inline{Type: "break", Text: "\n", Span: p.span(bodyEnd, bodyNext)})
					}
					bodyAt = bodyNext
				}
				next = afterClose
			} else if err = p.parseBlockLine(ctx, &b, line[prefix:], at+prefix); err != nil {
				return err
			}
			if err = p.parsePublishingInline(ctx, d, &b, resourceIndex); err != nil {
				return err
			}
			if err = p.parseAdvancedInline(ctx, d, &b, resourceIndex); err != nil {
				return err
			}
			p.quotedHeading(&b)
			for _, n := range b.Inlines {
				if n.Gaiji != nil || len(n.Children) > 0 || len(n.Marks) > 0 {
					d.SchemaVersion = "0.4"
					break
				}
			}
		} else if line != "" {
			if err := p.count(at, end); err != nil {
				return err
			}
			b.Inlines = append(b.Inlines, document.Inline{Type: "text", Text: line, Span: b.Span})
		}
		d.Blocks = append(d.Blocks, b)
		at = next
	}
	return nil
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
	}
	return p.parseLine(ctx, b, line, at)
}

func (p *parser) quotedHeading(b *document.Block) {
	if b.Type != "paragraph" || len(b.Inlines) < 2 {
		return
	}
	last := b.Inlines[len(b.Inlines)-1]
	quoted, ok := strings.CutPrefix(annotation(last), "「")
	if !ok {
		return
	}
	for i, name := range headingNames {
		target, ok := strings.CutSuffix(quoted, "」は"+name)
		if !ok || target == "" {
			continue
		}
		var matches func(document.Inline) bool
		matches = func(n document.Inline) bool {
			if n.Type == "unknown" {
				return false
			}
			// Children carry the semantic base even when styling markers surround it.
			if (n.Type == "ruby" || n.Type == "group" || n.Type == "warichu") && len(n.Children) > 0 {
				for _, child := range n.Children {
					if !matches(child) {
						return false
					}
				}
				return true
			}
			var found bool
			target, found = strings.CutPrefix(target, n.PlainText())
			return found
		}
		for _, n := range b.Inlines[:len(b.Inlines)-1] {
			if !matches(n) {
				return
			}
		}
		if target != "" {
			return
		}
		b.Inlines = b.Inlines[:len(b.Inlines)-1]
		b.Type, b.Level = "heading", i+1
		p.updatePublishingWarnings(b.Span.Start, map[document.Span]bool{last.Span: true}, nil)
		return
	}
}

type parser struct {
	webNovel, hasCover bool
	source             decode.Source
	nodes              int
	warnings           []document.Diagnostic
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
		case '※':
			if strings.HasPrefix(s[i:], "※［＃") {
				return i
			}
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
	for i := range grapheme.Clusters(s) {
		r, _ := utf8.DecodeRuneInString(s[i:])
		var current *unicode.RangeTable
		switch {
		case grapheme.IsIdeograph(r) || strings.ContainsRune("仝々〆〇ヶ", r):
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

// Only gaiji and publishing styles can occur inside a compound explicit base.
func explicitBaseEnd(s string) (end int, compound bool) {
	for {
		end += marker(s[end:])
		gaiji := strings.HasPrefix(s[end:], "※［＃")
		if !gaiji && !strings.HasPrefix(s[end:], "［＃") {
			return
		}
		close := strings.Index(s[end:], "］")
		if close < 0 {
			return
		}
		if !gaiji {
			body := s[end+len("［＃") : end+close]
			_, refStyle := reference(body)
			style := styleNames[strings.TrimSuffix(body, "終わり")]
			if style == warichu || style == 0 && refStyle == 0 {
				return
			}
		}
		end += close + len("］")
		compound = true
	}
}

// Only the first rune to the right can affect the boundary decision.
func dividesCluster(left, right string) bool {
	if left == "" || right == "" {
		return false
	}
	_, size := utf8.DecodeRuneInString(right)
	for begin, end := range grapheme.Clusters(left + right[:size]) {
		if end >= len(left) {
			return begin < len(left) && len(left) < end
		}
	}
	return false
}

func (p *parser) decodedOffset(raw int) int {
	return sort.Search(len(p.source.Text)+1, func(i int) bool { return p.source.Offset(i) >= raw })
}

// Gaiji participate in a contiguous Han parent, including the Han suffix before the first gaiji.
func (p *parser) implicitChildren(b *document.Block, at int) []document.Inline {
	end := p.source.Offset(at)
	first := len(b.Inlines)
	for first > 0 {
		n := &b.Inlines[first-1]
		if n.Span.End != end {
			break
		}
		if n.Type == "text" {
			split := implicitBase(n.Text)
			if split == len(n.Text) {
				break
			}
			r, _ := utf8.DecodeRuneInString(n.Text[split:])
			if !grapheme.IsIdeograph(r) && !strings.ContainsRune("仝々〆〇ヶ", r) {
				break
			}
			if split > 0 {
				tail := *n
				tail.Text = n.Text[split:]
				tail.Span.Start = p.source.Offset(p.decodedOffset(n.Span.Start) + split)
				n.Text, n.Span.End = n.Text[:split], tail.Span.Start
				b.Inlines = append(b.Inlines, document.Inline{})
				copy(b.Inlines[first+1:], b.Inlines[first:])
				b.Inlines[first] = tail
				break
			}
		} else if n.Type != "gaiji" {
			break
		}
		end = n.Span.Start
		first--
	}
	children := append([]document.Inline(nil), b.Inlines[first:]...)
	b.Inlines = b.Inlines[:first]
	return children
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
				if value != "" && !dividesCluster(node.Text, line[n:]) {
					node.Type, node.Reading = "ruby", value
					r, _ := utf8.DecodeRuneInString(node.Text)
					if len(b.Inlines) > 0 && b.Inlines[len(b.Inlines)-1].Type == "gaiji" && (grapheme.IsIdeograph(r) || strings.ContainsRune("仝々〆〇ヶ", r)) {
						node.Children = p.implicitChildren(b, offset)
						node.Children = append(node.Children, document.Inline{Type: "text", Text: node.Text, Span: p.span(offset, offset+len(node.Text))})
						node.Text = ""
						node.Marks = []document.Span{p.span(offset+readingStart-len("《"), offset+readingStart), p.span(offset+n-len("》"), offset+n)}
					}
				} else {
					node.Type = "unknown"
					code, msg = "malformed-ruby", "invalid implicit ruby"
				}
			}
		}
		if n == 0 {
			node.Type = "unknown"
			switch {
			case strings.HasPrefix(line, "※［＃"):
				var ok bool
				node, n, ok = p.parseGaiji(line, offset)
				if !ok {
					n = len(line)
					node.Type = "unknown"
					code, msg = "malformed-gaiji", "incomplete gaiji annotation"
				}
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
				end, compound := explicitBaseEnd(line[baseStart:])
				n = baseStart + end
				code, msg = "malformed-ruby", "invalid explicit ruby"
				if strings.HasPrefix(line[n:], "《") {
					base := line[baseStart:n]
					readingStart := n + len("《")
					size, value := reading(line[readingStart:])
					n = readingStart + size
					var previous string
					if len(b.Inlines) > 0 {
						previous = b.Inlines[len(b.Inlines)-1].PlainText()
					}
					if base != "" && value != "" {
						warnStart := len(p.warnings)
						visible := base
						if compound {
							var children document.Block
							if err := p.parseLine(ctx, &children, base, offset+baseStart); err != nil {
								return err
							}
							var projection strings.Builder
							for _, child := range children.Inlines {
								if annotation(child) == "" {
									projection.WriteString(child.PlainText())
								}
							}
							visible = projection.String()
							node.Children = children.Inlines
						}
						if visible != "" && !dividesCluster(previous, visible) && !dividesCluster(visible, line[n:]) {
							code = ""
							node.Type, node.Reading = "ruby", value
							if compound {
								node.Marks = []document.Span{p.span(offset, offset+baseStart), p.span(offset+readingStart-len("《"), offset+readingStart), p.span(offset+n-len("》"), offset+n)}
							} else {
								node.Text = base
							}
						} else {
							node.Children = nil
							p.warnings = p.warnings[:warnStart]
						}
					}
				}
			case strings.HasPrefix(line, "《"):
				size, value := reading(line[len("《"):])
				n = len("《") + size
				code, msg = "malformed-ruby", "invalid reading without a base"
				if value != "" {
					code, msg = "unsupported-ruby", "reading without an eligible base"
					if len(b.Inlines) > 0 && b.Inlines[len(b.Inlines)-1].Type == "gaiji" && b.Inlines[len(b.Inlines)-1].Span.End == p.source.Offset(offset) {
						if dividesCluster(b.Inlines[len(b.Inlines)-1].PlainText(), line[n:]) {
							code, msg = "malformed-ruby", "implicit ruby would split an extended grapheme"
						} else {
							node.Children = p.implicitChildren(b, offset)
							node.Type, node.Reading, code = "ruby", value, ""
							node.Marks = []document.Span{p.span(offset, offset+len("《")), p.span(offset+n-len("》"), offset+n)}
						}
					}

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
		if len(node.Children) > 0 && !strings.HasPrefix(line, "｜") {
			node.Span.Start = node.Children[0].Span.Start
		}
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
