// Markdown input uses the bounded profile documented in docs/MARKDOWN.md.
package reader

import (
	"context"
	"fmt"
	"html"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/decode"
)

type mdParser struct {
	parser
	ctx    context.Context
	doc    *document.Document
	images map[string]bool
}

type mdLine struct{ start, end, next int }

// ReadMarkdown parses the Markdown input profile without accessing any resources.
func ReadMarkdown(ctx context.Context, r io.Reader, encoding string) (*document.Document, []document.Diagnostic, error) {
	src, ds, err := decode.Read(ctx, r, encoding)
	if err != nil {
		return nil, ds, err
	}
	d := &document.Document{SchemaVersion: "0.5", Metadata: document.Metadata{Title: "Untitled", Language: "ja"}, Blocks: []document.Block{}}
	p := mdParser{parser: parser{source: src}, ctx: ctx, doc: d, images: map[string]bool{}}
	for i, r := range src.Text {
		if !document.ValidRune(r) {
			span := p.span(i, i+utf8.RuneLen(r))
			return nil, []document.Diagnostic{{Code: "invalid-character", Severity: "error", Message: "character outside XML character range", Span: span}}, document.ErrInvalid
		}
	}
	at, literalEnd, ds, err := readMetadata(ctx, src.Text, 0, d)
	if err != nil {
		return nil, ds, err
	}
	for _, diag := range ds {
		diag.Span = p.span(diag.Span.Start, diag.Span.End)
		p.warnings = append(p.warnings, diag)
	}
	var lines []mdLine
	for at < len(src.Text) {
		if err = ctx.Err(); err != nil {
			return nil, p.warnings, err
		}
		end, next := lineBounds(src.Text, at)
		l := mdLine{at, end, next}
		if at < literalEnd {
			b, e := p.leaf("paragraph", l)
			if e != nil {
				return nil, p.warnings, e
			}
			if at < end {
				if e = p.count(at, end); e != nil {
					return nil, p.warnings, e
				}
				b.Inlines = append(b.Inlines, document.Inline{Type: "text", Text: p.text(l), Span: b.Span})
			}
			d.Blocks = append(d.Blocks, b)
		} else {
			if len(lines) >= document.MaxNodes {
				return nil, p.warnings, fmt.Errorf("%w: Markdown line limit", document.ErrInvalid)
			}
			lines = append(lines, l)
		}
		at = next
	}
	blocks, err := p.blocks(lines, 1)
	if err == nil && len(p.warnings) >= document.MaxNodes {
		err = fmt.Errorf("%w: Markdown diagnostic limit", document.ErrInvalid)
	}
	if err == nil {
		d.Blocks = append(d.Blocks, blocks...)
		err = d.ValidateContext(ctx)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return nil, p.warnings, err
	}
	return d, p.warnings, nil
}

func (p *mdParser) text(l mdLine) string { return p.source.Text[l.start:l.end] }
func (p *mdParser) leaf(kind string, l mdLine) (document.Block, error) {
	return document.Block{Type: kind, Span: p.span(l.start, l.end), Inlines: []document.Inline{}}, p.count(l.start, l.end)
}
func (p *mdParser) warn(code string, start, end int) {
	if len(p.warnings) >= document.MaxNodes {
		return
	}

	p.warnings = append(p.warnings, document.Diagnostic{Code: code, Severity: "warning", Message: "Markdown source preserved as literal text", Span: p.span(start, end)})
}

func mdIndent(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }
func mdRun(s string, ch byte) int {
	i := 0
	for i < len(s) && s[i] == ch {
		i++
	}
	return i
}

type mdMarker struct {
	kind                      string
	skip, level, start, width int
	char                      byte
}

var mdHTMLBlock = regexp.MustCompile(`(?i)^</?(?:address|article|aside|base|blockquote|body|caption|center|dd|details|dialog|div|dl|dt|fieldset|figcaption|figure|footer|form|frame|frameset|h[1-6]|head|header|hr|html|iframe|legend|li|link|main|menu|nav|ol|p|pre|script|section|style|summary|table|tbody|td|textarea|tfoot|th|thead|title|tr|ul)(?:[ 	>/]|$)`)
var mdRawTag = regexp.MustCompile(`(?i)^<(script|style|pre|textarea)(?:[ 	>]|$)`)

func mdBlockMarker(s string) mdMarker {
	i := mdIndent(s)
	if strings.Trim(s, " \t") == "" {
		return mdMarker{kind: "blank"}
	}
	if i > 3 || s[i] == '\t' {
		return mdMarker{kind: "indent"}
	}
	body := s[i:]
	if body[0] == '<' && (mdHTMLBlock.MatchString(body) || strings.HasPrefix(body, "<!") || strings.HasPrefix(body, "<?")) {
		return mdMarker{kind: "html", skip: i}
	}
	ch := body[0]
	run := mdRun(body, ch)
	switch ch {
	case '>':
		n := i + 1
		if n < len(s) && s[n] == ' ' {
			n++
		}
		return mdMarker{kind: "quote", skip: n}
	case '#':
		if run <= 6 && (run == len(body) || body[run] == ' ' || body[run] == '\t') {
			n := len(s) - len(strings.TrimLeft(body[run:], " \t"))
			return mdMarker{kind: "heading", level: run, skip: n}
		}
	case '`', '~':
		if run >= 3 && (ch != '`' || !strings.ContainsRune(body[run:], '`')) {
			return mdMarker{kind: "fence", skip: i + run, char: ch, width: run}
		}
	}
	if ch == '=' || ch == '-' {
		if strings.Trim(body[run:], " \t") == "" {
			level := 1
			if ch == '-' {
				level = 2
			}
			return mdMarker{kind: "setext", level: level, char: ch, width: run}
		}
	}
	if ch == '*' || ch == '-' || ch == '_' {
		count := 0
		for j := 0; j < len(body); j++ {
			if body[j] == ch {
				count++
			} else if body[j] != ' ' && body[j] != '\t' {
				count = 0
				break
			}
		}
		if count >= 3 {
			return mdMarker{kind: "rule"}
		}
	}
	n := 1
	start := 0
	if ch >= '0' && ch <= '9' {
		for n < len(body) && n <= 9 && body[n] >= '0' && body[n] <= '9' {
			n++
		}
		if n > 9 || n == len(body) || (body[n] != '.' && body[n] != ')') {
			return mdMarker{}
		}
		start, _ = strconv.Atoi(body[:n])
		ch = body[n]
		n++
	} else if ch != '-' && ch != '+' && ch != '*' {
		return mdMarker{}
	}
	if n < len(body) && body[n] != ' ' {
		return mdMarker{}
	}
	pad := mdIndent(body[n:])
	if pad > 4 {
		pad = 1
	}
	return mdMarker{kind: "list", skip: i + n + pad, width: i + n + max(pad, 1), char: ch, start: start}
}

// An ordered list can interrupt a paragraph only when it starts at one.
func mdContinuesParagraph(m mdMarker) bool {
	return m.kind == "" || m.kind == "list" && (m.char == '.' || m.char == ')') && m.start != 1
}

func (p *mdParser) blocks(lines []mdLine, depth int) ([]document.Block, error) {
	if depth > document.MaxBlockDepth {
		return nil, fmt.Errorf("%w: Markdown block nesting limit", document.ErrInvalid)
	}
	var out []document.Block
	for len(lines) > 0 {
		if err := p.ctx.Err(); err != nil {
			return nil, err
		}
		first := lines[0]
		s := p.text(first)
		m := mdBlockMarker(s)
		if m.kind == "setext" && m.char == '-' && m.width == 1 {
			i := mdIndent(s)
			m = mdMarker{kind: "list", char: '-', skip: len(s), width: i + 2}
		}
		if m.kind == "blank" {
			lines = lines[1:]
			continue
		}
		b, err := p.leaf("paragraph", first)
		if err != nil {
			return nil, err
		}
		n := 1
		switch m.kind {
		case "heading":
			b.Type, b.Level = "heading", m.level
			body := first
			body.start += m.skip
			v := strings.TrimRight(p.text(body), " \t")
			cut := len(strings.TrimRight(v, "#"))
			if cut < len(v) && (cut == 0 || v[cut-1] == ' ' || v[cut-1] == '\t') {
				v = strings.TrimRight(v[:cut], " \t")
			}
			body.end = body.start + len(v)
			b.Inlines, err = p.inlines(body)
		case "rule":
			b.Type = "rule"
		case "quote":
			b.Type = "quote"
			n = 0
			paragraph := false
			var fence mdMarker
			for n < len(lines) {
				v := p.text(lines[n])
				mark := mdBlockMarker(v)
				if mark.kind != "quote" {
					if !paragraph || !mdContinuesParagraph(mark) {
						break
					}
					n++
					continue
				}
				lines[n].start += mark.skip
				v = p.text(lines[n])
				mark = mdBlockMarker(v)
				if fence.kind != "" {
					if mark.kind == "fence" && mark.char == fence.char && mark.width >= fence.width && strings.Trim(v[mark.skip:], " \t") == "" {
						fence = mdMarker{}
					}
					paragraph = false
				} else {
					if mark.kind == "fence" {
						fence = mark
					}
					paragraph = mark.kind == "" || paragraph && mdContinuesParagraph(mark)
				}
				n++
			}
			b.Children, err = p.blocks(lines[:n], depth+1)
		case "list":
			b.Type, b.Ordered, b.Start = "list", m.char == '.' || m.char == ')', m.start
			n = 0
			for n < len(lines) {
				itemLine := lines[n]
				mark := mdBlockMarker(p.text(itemLine))
				if mark.kind == "setext" && mark.char == '-' && mark.width == 1 {
					v := p.text(itemLine)
					mark = mdMarker{kind: "list", char: '-', skip: len(v), width: mdIndent(v) + 2}
				}
				if mark.kind != "list" || mark.char != m.char {
					break
				}
				item, e := p.leaf("item", itemLine)
				if e != nil {
					return nil, e
				}
				begin := n
				lines[n].start += mark.skip
				n++
				for n < len(lines) {
					next := p.text(lines[n])
					if strings.Trim(next, " \t") == "" {
						lines[n].start = lines[n].end
						n++
						continue
					}
					if mdIndent(next) < mark.width {
						break
					}
					lines[n].start += mark.width
					n++
				}
				item.Span.End = p.source.Offset(lines[n-1].end)
				item.Children, e = p.blocks(lines[begin:n], depth+2)
				if e != nil {
					return nil, e
				}
				if len(item.Children) > 0 {
					item.Span.End = max(item.Span.End, item.Children[len(item.Children)-1].Span.End)
				}
				b.Children = append(b.Children, item)
			}
		case "fence":
			if strings.TrimSpace(s[m.skip:]) != "" {
				p.warnings = append(p.warnings, document.Diagnostic{Code: "markdown-fence-info", Severity: "warning", Message: "fence information string has no IR field", Span: p.span(first.start+m.skip, first.end)})
			}
			b.Type = "code"
			var content strings.Builder
			end := first.end
			for n < len(lines) {
				l := lines[n]
				v := p.text(l)
				i := mdIndent(v)
				r := mdRun(v[i:], m.char)
				if i <= 3 && r >= m.width && strings.Trim(v[i+r:], " \t") == "" {
					n++
					break
				}
				content.WriteString(v[min(i, m.skip-m.width):])
				if l.next > l.end {
					content.WriteByte('\n')
				}
				end = l.next
				n++
			}
			if content.Len() > 0 {
				if err = p.count(lines[1].start, end); err != nil {
					return nil, err
				}
				b.Inlines = append(b.Inlines, document.Inline{Type: "text", Text: content.String(), Span: p.span(lines[1].start, end)})
			}
			b.Span.End = p.source.Offset(max(end, lines[n-1].end))
		case "html":
			v := s[m.skip:]
			stop := ""
			switch {
			case strings.HasPrefix(v, "<!--"):
				stop = "-->"
			case strings.HasPrefix(v, "<![CDATA["):
				stop = "]]>"
			case strings.HasPrefix(v, "<?"):
				stop = "?>"
			case strings.HasPrefix(v, "<!"):
				stop = ">"
			default:
				if match := mdRawTag.FindStringSubmatch(v); match != nil {
					stop = "</" + strings.ToLower(match[1]) + ">"
				}
			}
			for n < len(lines) {
				if stop != "" {
					if strings.Contains(strings.ToLower(p.text(lines[n-1])), stop) {
						break
					}
				} else if strings.Trim(p.text(lines[n]), " 	") == "" {
					break
				}
				n++
			}
			p.warn("markdown-raw-html", first.start, lines[n-1].end)
			for i, l := range lines[:n] {
				if l.start < l.end {
					if e := p.count(l.start, l.end); e != nil {
						return nil, e
					}
					b.Inlines = append(b.Inlines, document.Inline{Type: "text", Text: p.text(l), Span: p.span(l.start, l.end)})
				}
				if i+1 < n {
					if e := p.count(l.end, l.next); e != nil {
						return nil, e
					}
					b.Inlines = append(b.Inlines, document.Inline{Type: "softbreak", Text: "\n", Span: p.span(l.end, l.next)})
				}
			}
		case "indent":
			p.warn("markdown-indented-code", first.start, first.end)
			if err = p.count(first.start, first.end); err == nil {
				b.Inlines = append(b.Inlines, document.Inline{Type: "text", Text: s, Span: b.Span})
			}
		default:
			if m.char == '-' && m.width >= 3 {
				b.Type = "rule"
				break
			}
			for n < len(lines) {
				mark := mdBlockMarker(p.text(lines[n]))
				if mark.kind == "setext" {
					b.Type, b.Level = "heading", mark.level
					break
				}
				if !mdContinuesParagraph(mark) {
					break
				}
				n++
			}
			for i, l := range lines[:n] {
				l.start += min(mdIndent(p.text(l)), 3)
				kind := "softbreak"
				if i+1 < n {
					v := p.text(l)
					trim := strings.TrimRight(v, " ")
					if len(v)-len(trim) >= 2 {
						kind = "break"
						l.end = l.start + len(trim)
					} else if slash := len(v) - len(strings.TrimRight(v, "\\")); slash%2 == 1 {
						kind = "break"
						l.end--
					} else {
						l.end = l.start + len(trim)
					}
				}
				in, e := p.inlines(l)
				if e != nil {
					return nil, e
				}
				b.Inlines = append(b.Inlines, in...)
				if i+1 < n {
					if e = p.count(l.end, l.next); e != nil {
						return nil, e
					}
					b.Inlines = append(b.Inlines, document.Inline{Type: kind, Text: "\n", Span: p.span(l.end, l.next)})
				}
			}
			if b.Type == "heading" {
				n++
			}
		}
		if err != nil {
			return nil, err
		}
		b.Span.End = max(b.Span.End, p.source.Offset(lines[n-1].end))
		if len(b.Children) > 0 {
			b.Span.End = max(b.Span.End, b.Children[len(b.Children)-1].Span.End)
		}
		out = append(out, b)
		lines = lines[n:]
	}
	return out, nil
}

var mdEntity = regexp.MustCompile(`^&(?:[A-Za-z][A-Za-z0-9]{1,31}|#[0-9]{1,7}|#[xX][0-9A-Fa-f]{1,6});`)
var mdExtensionLine = regexp.MustCompile(`^(?:\[[^]]+\]:|\[[ xX]\] |\|? *:?-+:? *(?:\| *:?-+:? *)+\|?$)`)

func mdPunct(c byte) bool {
	return c >= 33 && c <= 47 || c >= 58 && c <= 64 || c >= 91 && c <= 96 || c >= 123 && c <= 126
}

// index matching delimiters once so malformed input never repeatedly searches to EOF.
type mdPairs struct {
	close map[int]int
	width map[int]int
}

func mdIndex(ctx context.Context, s string) (mdPairs, error) {
	p := mdPairs{map[int]int{}, map[int]int{}}
	type key struct {
		ch  byte
		run int
	}
	stacks := map[key][]int{}
	lastTick := map[int]int{}
	for i, runs := 0, 0; i < len(s); {
		j := strings.IndexByte(s[i:], '`')
		if j < 0 {
			break
		}
		i += j
		n := mdRun(s[i:], '`')
		if prev, ok := lastTick[n]; ok {
			p.close[prev] = i
		}
		lastTick[n] = i
		runs++
		if runs > document.MaxNodes {
			return p, fmt.Errorf("%w: Markdown delimiter limit", document.ErrInvalid)
		}
		i += n
	}
	var brackets, parens []int
	angle := -1
	tokens := 0
	for i := 0; i < len(s); {
		j := strings.IndexAny(s[i:], "\\`*_[]()<>~")
		if j < 0 {
			break
		}
		i += j
		if err := ctx.Err(); err != nil {
			return p, err
		}
		tokens++
		if tokens > document.MaxNodes {
			return p, fmt.Errorf("%w: Markdown delimiter limit", document.ErrInvalid)
		}
		ch := s[i]
		n := 1
		switch ch {
		case '\\':
			if i+1 < len(s) && mdPunct(s[i+1]) {
				n++
			}
		case '[':
			brackets = append(brackets, i)
		case '(':
			parens = append(parens, i)
		case ']':
			if k := len(brackets); k > 0 {
				p.close[brackets[k-1]] = i
				brackets = brackets[:k-1]
			}
		case ')':
			if k := len(parens); k > 0 {
				p.close[parens[k-1]] = i
				parens = parens[:k-1]
			}
		case '<':
			if i > 0 && s[i-1] == '(' {
				if j := strings.IndexAny(s[i+1:], "<>"); j >= 0 && s[i+1+j] == '>' {
					n = j + 2
					break
				}
			}
			angle = i
		case '>':
			if angle >= 0 {
				p.close[angle] = i
				angle = -1
			}
		case '`':
			n = mdRun(s[i:], ch)
			p.width[i] = n
			if last, ok := p.close[i]; ok {
				n = last + n - i
			}
		case '*', '_', '~':
			n = mdRun(s[i:], ch)
			p.width[i] = n
			if n > 3 || ch == '~' && n != 2 {
				break
			}
			before, _ := utf8.DecodeLastRuneInString(s[:i])
			after, _ := utf8.DecodeRuneInString(s[i+n:])
			bw := i == 0 || unicode.IsSpace(before)
			aw := i+n == len(s) || unicode.IsSpace(after)
			bp := unicode.IsPunct(before) || unicode.IsSymbol(before)
			ap := unicode.IsPunct(after) || unicode.IsSymbol(after)
			left := !aw && (!ap || bw || bp)
			right := !bw && (!bp || aw || ap)
			k := key{ch, n}
			stack := stacks[k]
			if right && (ch != '_' || !left || ap) && len(stack) > 0 {
				p.close[stack[len(stack)-1]] = i
				stacks[k] = stack[:len(stack)-1]
			} else if left && (ch != '_' || !right || bp) {
				stacks[k] = append(stack, i)
			}
		}
		i += n
	}
	return p, nil
}

func mdUnescape(s string) string {
	var out strings.Builder
	for len(s) > 0 {
		i := strings.IndexAny(s, "\\&")
		if i < 0 {
			out.WriteString(s)
			break
		}
		out.WriteString(s[:i])
		s = s[i:]
		if s[0] == '\\' && len(s) > 1 && mdPunct(s[1]) {
			out.WriteByte(s[1])
			s = s[2:]
			continue
		}
		if s[0] == '&' {
			if raw := mdEntity.FindString(s); raw != "" {
				out.WriteString(mdDecodeEntity(raw))
				s = s[len(raw):]
				continue
			}
		}
		out.WriteByte(s[0])
		s = s[1:]
	}
	return out.String()
}

func mdDecodeEntity(raw string) string {
	if strings.HasPrefix(raw, "&#") {
		num := raw[2 : len(raw)-1]
		base := 10
		if num[0] == 'x' || num[0] == 'X' {
			base = 16
			num = num[1:]
		}
		value, _ := strconv.ParseUint(num, base, 32)
		r := rune(value)
		if !utf8.ValidRune(r) || !document.ValidRune(r) {
			return "\uFFFD"
		}
		return string(r)
	}
	decoded := html.UnescapeString(raw)
	// The standard library also decodes a legacy prefix of some unknown names.
	if strings.HasSuffix(decoded, ";") && decoded != ";" {
		return raw
	}
	return decoded
}

func (p *mdParser) inlines(l mdLine) ([]document.Inline, error) {
	s := p.text(l)
	if mdExtensionLine.MatchString(s) {
		p.warn("markdown-unsupported", l.start, l.end)
		if err := p.count(l.start, l.end); err != nil {
			return nil, err
		}
		return []document.Inline{{Type: "text", Text: s, Span: p.span(l.start, l.end)}}, nil
	}
	pairs, err := mdIndex(p.ctx, s)
	if err != nil {
		return nil, err
	}
	var parse func(begin, end, depth int, insideLink bool) ([]document.Inline, error)
	parse = func(begin, end, depth int, insideLink bool) ([]document.Inline, error) {
		if depth > document.MaxInlineDepth {
			return nil, fmt.Errorf("%w: Markdown inline nesting limit", document.ErrInvalid)
		}
		out := []document.Inline{}
		var literal strings.Builder
		start := begin
		flush := func(i int) error {
			if literal.Len() == 0 {
				return nil
			}
			if e := p.count(l.start+start, l.start+i); e != nil {
				return e
			}
			out = append(out, document.Inline{Type: "text", Text: literal.String(), Span: p.span(l.start+start, l.start+i)})
			literal.Reset()
			return nil
		}
		for i := begin; i < end; {
			if err := p.ctx.Err(); err != nil {
				return nil, err
			}
			j := strings.IndexAny(s[i:end], "\\&`*_![]<~")
			if j < 0 {
				literal.WriteString(s[i:end])
				break
			}
			literal.WriteString(s[i : i+j])
			i += j
			n := max(1, pairs.width[i])
			stop := i + n
			close, paired := pairs.close[i]
			paired = paired && close < end
			var node document.Inline
			switch s[i] {
			case '\\':
				if i+1 < end && mdPunct(s[i+1]) {
					literal.WriteByte(s[i+1])
					i += 2
					continue
				}
			case '&':
				if raw := mdEntity.FindString(s[i:end]); raw != "" {
					literal.WriteString(mdDecodeEntity(raw))
					i += len(raw)
					continue
				}
			case '<', '~':
				if paired && (s[i] == '~' || i+1 < close && (s[i+1] == '!' || s[i+1] == '/' || s[i+1] == '?' || s[i+1] >= 'A' && s[i+1] <= 'Z' || s[i+1] >= 'a' && s[i+1] <= 'z')) {
					stop = close + n
					p.warn("markdown-unsupported", l.start+i, l.start+stop)
				}
			case '`':
				if paired && close+n <= end {
					stop = close + n
					v := s[i+n : close]
					if strings.HasPrefix(v, " ") && strings.HasSuffix(v, " ") && strings.Trim(v, " ") != "" {
						v = v[1 : len(v)-1]
					}
					node.Type, node.Text = "code", v
				}
			case '*', '_':
				if paired && close+n <= end && i+n < close {
					stop = close + n
					childDepth := depth + 1
					if n == 3 {
						childDepth++
					}
					children, e := parse(i+n, close, childDepth, insideLink)
					if e != nil {
						return nil, e
					}
					node.Type = "emphasis"
					if n == 2 {
						node.Type = "strong"
					}
					if n == 3 {
						if e := p.count(l.start+i+1, l.start+stop-1); e != nil {
							return nil, e
						}
						children = []document.Inline{{Type: "strong", Children: children, Span: p.span(l.start+i+1, l.start+stop-1)}}
					}
					node.Children = children
				}
			case '[', '!':
				open := i
				if s[i] == '!' {
					open++
					if open >= end || s[open] != '[' {
						break
					}
				}
				label, ok := pairs.close[open]
				if !ok || label >= end {
					break
				}
				dest := label + 1
				if dest < end && s[dest] == '[' {
					if last, ok := pairs.close[dest]; ok && last < end {
						stop = last + 1
						p.warn("markdown-reference-link", l.start+i, l.start+stop)
					}
					break
				}
				if dest >= end || s[dest] != '(' {
					stop = label + 1
					p.warn("markdown-reference-link", l.start+i, l.start+stop)
					break
				}
				last, ok := pairs.close[dest]
				if !ok || last >= end {
					break
				}
				stop = last + 1
				raw := strings.Trim(s[dest+1:last], " \t")
				href, rest := raw, ""
				if strings.HasPrefix(raw, "<") {
					if i := strings.IndexByte(raw, '>'); i >= 0 {
						href, rest = raw[1:i], raw[i+1:]
					}
				} else if i := strings.IndexAny(raw, " \t"); i >= 0 {
					href, rest = raw[:i], raw[i:]
				}
				href = mdUnescape(href)
				code := ""
				if open != i && document.ValidateResourcePath(href) != nil {
					code = "markdown-unsafe-image"
				}
				if open == i && !document.ValidLink(href) {
					code = "markdown-unsafe-link"
				}
				if code != "" {
					span := p.span(l.start+i, l.start+stop)
					p.warnings = append(p.warnings, document.Diagnostic{Code: code, Severity: "error", Message: "unsafe Markdown destination", Span: span})
					return nil, fmt.Errorf("%w: unsafe Markdown destination at byte %d", document.ErrInvalid, span.Start)
				}
				if strings.TrimSpace(rest) != "" {
					p.warn("markdown-link-title", l.start+i, l.start+stop)
					break
				}
				if open != i {
					id := document.ResourceID(href)
					if !p.images[id] {
						if len(p.images) >= document.MaxResources {
							return nil, fmt.Errorf("%w: image count", document.ErrInvalid)
						}
						p.images[id] = true
						p.doc.Resources = append(p.doc.Resources, document.Resource{ID: id, Path: href})
					}
					node.Type, node.ResourceID, node.Text = "image", id, mdUnescape(s[open+1:label])
				} else {
					if insideLink {
						p.warn("markdown-nested-link", l.start+i, l.start+stop)
						break
					}
					node.Type, node.Href = "link", href
					node.Children, err = parse(open+1, label, depth+1, true)
					if err != nil {
						return nil, err
					}
				}
			}
			if node.Type == "" {
				literal.WriteString(s[i:stop])
				i = stop
				continue
			}
			if e := flush(i); e != nil {
				return nil, e
			}
			if e := p.count(l.start+i, l.start+stop); e != nil {
				return nil, e
			}
			node.Span = p.span(l.start+i, l.start+stop)
			out = append(out, node)
			i = stop
			start = i
		}
		return out, flush(end)
	}
	return parse(0, len(s), 1, false)
}
