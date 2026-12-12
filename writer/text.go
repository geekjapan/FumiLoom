// Markdown and TXT are single-file outputs. All resource fallbacks are visible text.
package writer

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
)

func lf(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n") }

func fieldValue(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(lf(s), "\n", " "))
}

var markdownHeaderEscapes = strings.NewReplacer(
	"\\", "\\\\", "<", "\\<", ">", "\\>", "[", "\\[", "]", "\\]", "!", "\\!",
	"`", "\\`", "*", "\\*", "_", "\\_", "~", "\\~", "&", "\\&",
)

func headerValue(md bool, s string) string {
	s = fieldValue(s)
	if md {
		return markdownHeaderEscapes.Replace(s)
	}
	return s
}

func metadataFields(m document.Metadata, field func(string, string)) {
	field("title", m.Title)
	for _, author := range m.Authors {
		field("author", author)
	}
	field("language", m.Language)
	if m.Identifier != "" {
		field("identifier", m.Identifier)
	}
	if m.Modified != "" {
		field("modified", m.Modified)
	}
}

type textPage struct {
	ctx context.Context
	dst io.Writer
	md  bool
	err error
}

// prefix is consumed on the first physical line of a list item.
type linePrefix struct{ first, rest string }

func (p *textPage) line(pre *linePrefix, s string) {
	if p.err != nil {
		return
	}
	if p.err = p.ctx.Err(); p.err != nil {
		return
	}
	_, p.err = io.WriteString(p.dst, pre.first+s+"\n")
	pre.first = pre.rest
}

func writeText(ctx context.Context, w io.Writer, format string, d *document.Document) error {
	p := textPage{ctx: ctx, dst: w, md: format == "markdown"}
	pre := linePrefix{}
	m := d.Metadata
	header := m.Title != "Untitled" || m.Language != "ja" || len(m.Authors) > 0 || m.Identifier != "" || m.Modified != ""
	// A literal first line must never become a metadata directive on reread.
	if !p.md && len(d.Blocks) > 0 && len(d.Blocks[0].Inlines) > 0 {
		header = header || strings.HasPrefix(p.inlines(d.Blocks[0].Inlines, false, 0), "#!fumiloom")
	}
	if header {
		p.line(&pre, "#!fumiloom")
		metadataFields(m, func(k, v string) { p.line(&pre, k+": "+headerValue(p.md, v)) })
		p.line(&pre, "#!end")
	}
	p.blocks(&pre, d.Blocks)
	return p.err
}

func longestTicks(s string) int {
	longest, n := 0, 0
	for _, c := range s {
		if c == '`' {
			n++
			longest = max(longest, n)
		} else {
			n = 0
		}
	}
	return longest
}

func (p *textPage) blocks(pre *linePrefix, blocks []document.Block) {
	alternate := false
	for i, b := range blocks {
		if p.err != nil {
			return
		}
		if p.md && i > 0 {
			p.line(pre, "")
		}
		if i > 0 && blocks[i-1].Type == "list" && b.Type == "list" {
			alternate = !alternate
		} else {
			alternate = false
		}
		switch b.Type {
		case "list":
			bullet := "- "
			if p.md {
				for _, item := range b.Children {
					if len(item.Children) == 0 {
						bullet = "* "
						break
					}
				}
			}
			for j, item := range b.Children {
				mark := bullet
				if alternate {
					mark = "+ "
				}
				if b.Ordered {
					// Only the first marker determines the start; keep markers at nine digits.
					mark = strconv.Itoa(min(999999999, b.Start+j)) + ". "
					if alternate {
						mark = strings.TrimSuffix(mark, ". ") + ") "
					}
				}
				child := linePrefix{pre.first + mark, pre.rest + strings.Repeat(" ", len(mark))}
				if len(item.Children) == 0 {
					p.line(&child, "")
				} else {
					p.blocks(&child, item.Children)
				}
				pre.first = pre.rest
			}
		case "quote":
			child := linePrefix{pre.first + "> ", pre.rest + "> "}
			if len(b.Children) == 0 {
				p.line(&child, "")
			} else {
				p.blocks(&child, b.Children)
			}
			pre.first = pre.rest
		case "rule", "boundary":
			p.line(pre, "---")
		case "code":
			s := ""
			if len(b.Inlines) > 0 {
				s = lf(b.Inlines[0].Text)
			}
			// The fence must be longer than any delimiter run in the literal.
			fence := strings.Repeat("`", max(3, longestTicks(s)+1))
			if p.md {
				p.line(pre, fence)
			}
			if s != "" {
				for line := range strings.SplitSeq(strings.TrimSuffix(s, "\n"), "\n") {
					p.line(pre, line)
				}
			}
			if p.md {
				p.line(pre, fence)
			}
		default:
			s := p.inlines(b.Inlines, b.Type == "heading", 0)
			if b.Type == "heading" {
				s = strings.Repeat("#", max(1, b.Level)) + " " + s
			}
			for line := range strings.SplitSeq(s, "\n") {
				p.line(pre, line)
			}
		}
	}
}

func mdLiteral(s string) string {
	var out strings.Builder
	for i, r := range s {
		switch {
		case r == '\r':
			out.WriteString("&#13;")
		case r == '\n':
			out.WriteString("&#10;")
		case r == '\t':
			out.WriteString("&#9;")
		case r == '\ufeff':
			out.WriteString("&#65279;")
		case r == ' ' && (i == 0 || i+1 == len(s) || s[i-1] == ' '):
			out.WriteString("&#32;")
		case strings.ContainsRune("\\`*_#[]()!<>+-=.|~&", r):
			out.WriteByte('\\')
			out.WriteRune(r)
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

// Encoded delimiters keep the destination opaque to Markdown inline tokenizers.
var mdDestination = strings.NewReplacer("&", "&amp;", "(", "&#40;", ")", "&#41;", "[", "&#91;", "]", "&#93;", "`", "&#96;", "*", "&#42;", "_", "&#95;")

func (p *textPage) literal(s string) string {
	if p.md {
		return mdLiteral(s)
	}
	return lf(s)
}

func boldInline(n document.Inline) bool { return n.Layout != nil && n.Layout.Bold }
func styledInline(n document.Inline) bool {
	return n.Type == "emphasis" || n.Type == "strong" || boldInline(n)
}

func hasInlineBreak(nodes []document.Inline) bool {
	for _, n := range nodes {
		if n.Type == "break" || n.Type == "softbreak" || hasInlineBreak(n.Children) {
			return true
		}
	}
	return false
}

// Neighboring word characters encoded as entities let emphasis delimiters flank punctuation and nest inside words.
func mdNeighbor(s string, afterStyle, beforeStyle bool) string {
	var first, last string
	if afterStyle && len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		first = "&#" + strconv.Itoa(int(r)) + ";"
		s = s[n:]
	}
	if beforeStyle && len(s) > 0 {
		r, n := utf8.DecodeLastRuneInString(s)
		last = "&#" + strconv.Itoa(int(r)) + ";"
		s = s[:len(s)-n]
	}
	return first + mdLiteral(s) + last
}

func mdMark(n document.Inline, parent, previous byte, last bool) (byte, bool) {
	if !styledInline(n) {
		return 0, false
	}
	if hasInlineBreak(n.Children) || (last && parent != 0 && previous != 0 && previous != parent) {
		return 0, true
	}
	if previous == '*' || previous == 0 && parent == '*' {
		return '_', false
	}
	return '*', false
}

func edgeBreak(nodes []document.Inline, i int) bool {
	return i == 0 || i+1 == len(nodes) || nodes[i-1].Type == "break" || nodes[i-1].Type == "softbreak" || nodes[i+1].Type == "break" || nodes[i+1].Type == "softbreak"
}

func (p *textPage) inlines(nodes []document.Inline, heading bool, parentMark byte) string {
	var out strings.Builder
	var previousMark byte
	for i := 0; i < len(nodes); i++ {
		n := nodes[i]
		mark := byte(0)
		if p.md {
			mark, _ = mdMark(n, parentMark, previousMark, i+1 == len(nodes))
		}

		if p.err = p.ctx.Err(); p.err != nil {
			break
		}
		content := p.literal(n.Text)
		if p.md && n.Type == "text" {
			content = mdNeighbor(n.Text, i > 0 && styledInline(nodes[i-1]), i+1 < len(nodes) && styledInline(nodes[i+1]))
		}
		if n.Children != nil {
			content = p.inlines(n.Children, heading, mark)
		}
		switch n.Type {
		case "break", "softbreak":
			content = "\n"
			if p.md && heading {
				content = " "
			} else if p.md && edgeBreak(nodes, i) {
				content = "&#10;"
			} else if p.md && n.Type == "break" {
				content = "\\\n"
			}
		case "strong", "emphasis":
			if mark != 0 {
				delim := string(mark)
				if n.Type == "strong" {
					delim += delim
				}
				content = delim + content + delim
			}
		case "link":
			if p.md && hasInlineBreak(n.Children) {
				content += " " + p.literal("("+n.Href+")")
			} else if p.md {
				content = "[" + content + "](<" + mdDestination.Replace(n.Href) + ">)"
			} else {
				content += " (" + n.Href + ")"
			}
		case "code":
			content = lf(n.Text)
			if p.md {
				// Adjacent spans with the same styling are one code run.
				if i+1 < len(nodes) && nodes[i+1].Type == "code" && !boldInline(nodes[i+1]) && !boldInline(n) {
					var code strings.Builder
					code.WriteString(content)
					for i+1 < len(nodes) && nodes[i+1].Type == "code" && !boldInline(nodes[i+1]) {
						i++
						code.WriteString(lf(nodes[i].Text))
					}
					content = code.String()
				}
				content = strings.ReplaceAll(content, "\n", " ")
				ticks := strings.Repeat("`", longestTicks(content)+1)
				if strings.HasPrefix(content, "`") || strings.HasSuffix(content, "`") || (strings.HasPrefix(content, " ") && strings.HasSuffix(content, " ") && strings.Trim(content, " ") != "") {
					content = " " + content + " "
				}
				content = ticks + content + ticks
			}
		case "ruby":
			content += "（" + p.literal(n.Reading) + "）"
		case "kanbun":
			content += p.literal(n.Reading) + p.literal(n.Text)
		case "warichu":
			content = "（" + content + "）"
		case "gaiji":
			content = p.literal(n.PlainText())
			if n.Gaiji.Status == "image" {
				content = "［画像：" + content + "］"
			}
		case "image":
			if content == "" {
				content = "［画像］"
			} else {
				content = "［画像：" + content + "］"
			}
		}
		if mark != 0 && boldInline(n) && n.Type != "strong" {
			delim := strings.Repeat(string(mark), 2)
			if n.Type == "emphasis" {
				if mark == '*' {
					delim = "__"
				} else {
					delim = "**"
				}
			}
			content = delim + content + delim
		}
		if p.md && mark == 0 && styledInline(n) && previousMark != 0 {
			// A flattened style can abut another style's closing underscore.
			r, size := utf8.DecodeRuneInString(content)
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				content = "&#" + strconv.Itoa(int(r)) + ";" + content[size:]
			}
		}
		previousMark = mark
		out.WriteString(content)
	}
	return out.String()
}

func textDiagnostics(format string, d *document.Document) []document.Diagnostic {
	md := format == "markdown"
	var ds []document.Diagnostic
	source := d.Source
	warn := func(id, msg string, span document.Span) {
		ds = append(ds, document.Diagnostic{Code: "FL-W-OUTPUT-" + id, Severity: "warning", Message: msg, Span: span, Source: source})
	}
	metaLoss := false
	metadataFields(d.Metadata, func(_, v string) { metaLoss = metaLoss || headerValue(md, v) != v })
	if metaLoss {
		warn("METADATA", "metadata normalized or escaped for a safe single-line header", document.Span{})
	}
	if d.WritingMode == "vertical" {
		warn("WRITING-MODE", "vertical writing rendered as horizontal lines", document.Span{})
	}
	var inlines func([]document.Inline, bool, byte)
	inlines = func(nodes []document.Inline, heading bool, parent byte) {
		var previous byte
		for i, n := range nodes {
			mark, flatten := mdMark(n, parent, previous, i+1 == len(nodes))
			if md && (flatten || n.Type == "link" && hasInlineBreak(n.Children)) {
				warn("INLINE-FORMAT", "inline style or link rendered as text across unsupported Markdown boundaries", n.Span)
			}
			previous = mark
			if l := n.Layout; l != nil && (l.WritingMode == "vertical" || l.Combine || l.Emphasis != "" || (!md && l.Bold)) {
				warn("LAYOUT", "inline typography flattened", n.Span)
			}
			switch n.Type {
			case "ruby", "kanbun", "warichu":
				warn(strings.ToUpper(n.Type), "annotation rendered as reading-order text", n.Span)
			case "image":
				warn("IMAGE", "image replaced by visible alternative text", n.Span)
			case "gaiji":
				if n.Gaiji.Status == "image" {
					warn("IMAGE", "gaiji image replaced by visible alternative text", n.Span)
				} else {
					warn("GAIJI", "gaiji rendered as text without its resolution record", n.Span)
				}
			case "unknown":
				warn("UNKNOWN", "unknown annotation retained as literal text", n.Span)
			case "emphasis", "strong", "link", "code":
				if !md || n.Type == "code" && strings.ContainsAny(n.Text, "\n\r") {
					warn(strings.ToUpper(n.Type), "inline formatting approximated in text", n.Span)
				}
			case "break", "softbreak":
				if heading && md {
					warn("HEADING-BREAK", "heading line break rendered as a space", n.Span)
				} else if md && edgeBreak(nodes, i) {
					warn("BREAK", "break at a paragraph edge or adjacent to another break rendered as a literal newline character", n.Span)
				}
			}
			inlines(n.Children, heading, mark)
		}
	}
	for _, top := range d.Blocks {
		source = d.Source
		if top.Source != "" {
			source = top.Source
		}
		for b := range document.WalkBlocks([]document.Block{top}) {
			if b.Role != "" {
				warn("ROLE", b.Role+" role omitted", b.Span)
			}
			if l := b.Layout; l != nil && (l.WritingMode == "vertical" || l.Indent != 0 || l.Raise != 0 || l.Align != "") {
				warn("LAYOUT", "block typography flattened", b.Span)
			}
			switch b.Type {
			case "boundary":
				warn("BOUNDARY", "publication boundary rendered as a horizontal separator", b.Span)
			case "paragraph":
				if md && len(b.Inlines) == 0 {
					warn("EMPTY-PARAGRAPH", "empty paragraph rendered as blank space", b.Span)
				}
			case "heading", "quote", "list", "code", "rule":
				if !md {
					warn(strings.ToUpper(b.Type), fmt.Sprintf("%s represented using plain text", b.Type), b.Span)
				}
				if md && b.Type == "code" && len(b.Inlines) > 0 && (!strings.HasSuffix(b.Inlines[0].Text, "\n") || strings.Contains(b.Inlines[0].Text, "\r")) {
					warn("CODE-LINE", "fenced code normalized to LF-terminated lines", b.Span)
				}
			}
			inlines(b.Inlines, b.Type == "heading", 0)
		}
	}
	return ds
}
