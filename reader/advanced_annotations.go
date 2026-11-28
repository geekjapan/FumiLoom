package reader

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/gaiji"
	"github.com/geekjapan/FumiLoom/internal/grapheme"
)

func (p *parser) parseGaiji(line string, offset int) (document.Inline, int, bool) {
	const prefix = "※［＃"
	if !strings.HasPrefix(line, prefix) {
		return document.Inline{}, 0, false
	}
	end := strings.Index(line, "］")
	if end < 0 {
		return document.Inline{}, 0, false
	}
	body := line[len(prefix):end]
	raw := line[:end+len("］")]
	if strings.Contains(body, "［＃") {
		depth := 1
		for i, r := range line[len(prefix):] {
			switch {
			case r == '［' && strings.HasPrefix(line[len(prefix)+i:], "［＃"):
				depth++
			case r == '］':
				depth--
			}
			if depth == 0 {
				raw = line[:len(prefix)+i+len("］")]
				break
			}
		}
		if depth != 0 {
			return document.Inline{}, 0, false
		}
		span := p.span(offset, offset+len(raw))
		p.warnings = append(p.warnings, document.Diagnostic{Code: "malformed-gaiji", Severity: "warning", Message: "nested gaiji annotation", Span: span})
		return document.Inline{Type: "unknown", Text: raw, Span: span}, len(raw), true
	}
	span := p.span(offset, offset+len(raw))
	if strings.HasSuffix(body, "）入る") {
		if _, _, _, _, ok, err := imageDeclaration(body); !ok && err == nil {
			p.warnings = append(p.warnings, document.Diagnostic{Code: "invalid-publishing-annotation", Severity: "warning", Message: "gaiji image needs a description and valid optional dimensions", Span: span})
			return document.Inline{Type: "unknown", Text: raw, Span: span}, len(raw), true
		}
	}
	return document.Inline{Type: "gaiji", Gaiji: gaiji.Parse(body, raw), Span: span}, len(raw), true
}

func addResource(path string, d *document.Document, resources map[string]int) (string, bool) {
	if idx, found := resources[path]; found {
		return d.Resources[idx].ID, true
	}
	if len(d.Resources) >= document.MaxResources {
		return "", false
	}
	id := document.ResourceID(path)
	resources[path] = len(d.Resources)
	d.Resources = append(d.Resources, document.Resource{ID: id, Path: path})
	return id, true
}

func kunten(body string) (mark, reading string) {
	if body == "レ" {
		return body, ""
	}
	name := strings.TrimSuffix(body, "レ")
	if utf8.RuneCountInString(name) == 1 && strings.Contains("一二三四五六七八九十上中下甲乙丙丁天地人", name) {
		return body, ""
	}
	body, ok := strings.CutPrefix(body, "（")
	if !ok {
		return "", ""
	}
	body, ok = strings.CutSuffix(body, "）")
	first, _ := utf8.DecodeRuneInString(body)
	if ok && unicode.In(first, unicode.Han, unicode.Hiragana, unicode.Katakana) && strings.IndexFunc(body, func(r rune) bool {
		return !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) && r != 'ー' && !unicode.IsMark(r)
	}) < 0 {
		return "", body
	}
	return "", ""
}

func hasKuntenBase(n document.Inline) bool {
	if n.Type == "gaiji" {
		return true
	}
	if (n.Type == "text" || n.Type == "ruby") && strings.ContainsFunc(n.Text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return true
	}
	for _, child := range n.Children {
		if hasKuntenBase(child) {
			return true
		}
	}
	return false
}

// One annotation applies to the preceding grapheme, including its variation selector.
// A printed 竪点 stays with its base, and a ruby's base and reading stay together.
func (p *parser) kuntenBase(base document.Inline) (head, child document.Inline, ok bool) {
	switch base.Type {
	case "gaiji":
		return head, base, true
	case "ruby":
		return head, base, hasKuntenBase(base)
	case "text":
		text := strings.TrimSuffix(base.Text, "‐")
		start := 0
		for i := range grapheme.Clusters(text) {
			start = i
		}
		r, _ := utf8.DecodeRuneInString(text[start:])
		if !unicode.Is(unicode.Han, r) {
			break
		}
		if start != 0 {
			decoded := p.decodedOffset(base.Span.Start)
			boundary := p.source.Offset(decoded + start)
			head = base
			head.Text, head.Span.End = base.Text[:start], boundary
			base.Text, base.Span.Start = base.Text[start:], boundary
		}
		return head, base, true
	}
	return head, child, false
}

func (p *parser) parseAdvancedInline(ctx context.Context, d *document.Document, b *document.Block, resources map[string]int) error {
	handled := map[document.Span]bool{}
	problems := map[document.Span]string{}
	var fold func([]document.Inline) ([]document.Inline, error)
	fold = func(nodes []document.Inline) ([]document.Inline, error) {
		out := nodes[:0]
		for i := 0; i < len(nodes); i++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			n := nodes[i]
			if len(n.Children) > 0 {
				children, err := fold(n.Children)
				if err != nil {
					return nil, err
				}
				n.Children = children
			}
			if g := n.Gaiji; g != nil && strings.HasSuffix(g.Raw, "）入る］") {
				body := g.Raw[len("※［＃") : len(g.Raw)-len("］")]
				alt, path, w, h, ok, err := imageDeclaration(body)
				if err != nil {
					return nil, p.publishingError(b.Span.Start, n.Span, "invalid-resource-path", "invalid gaiji image resource path", handled, problems)
				}
				if ok {
					id, found := addResource(path, d, resources)
					if !found {
						return nil, p.publishingError(b.Span.Start, n.Span, "resource-limit", "image resource count exceeds limit", handled, problems)
					}
					g.Description, g.Status, g.Provenance = alt, "image", "manuscript"
					n.ResourceID, n.Width, n.Height = id, w, h
				}
			}
			mark, reading := kunten(annotation(n))
			if mark == "" && reading == "" {
				out = append(out, n)
				continue
			}
			end := i + 1
			valid := true
			for end < len(nodes) && nodes[end-1].Span.End == nodes[end].Span.Start {
				m, r := kunten(annotation(nodes[end]))
				if m == "" && r == "" {
					break
				}
				if end == i+1 && reading != "" && m != "" {
					mark = m
				} else {
					valid = false
				}
				end++
			}
			var head, child document.Inline
			if valid && len(out) > 0 && out[len(out)-1].Span.End == n.Span.Start {
				head, child, valid = p.kuntenBase(out[len(out)-1])
			} else {
				valid = false
			}
			if valid {
				out = out[:len(out)-1]
				if head.Type != "" {
					out = append(out, head)
				}
				k := document.Inline{Type: "kanbun", Reading: reading, Text: mark, Children: []document.Inline{child}, Span: document.Span{Start: child.Span.Start, End: nodes[end-1].Span.End}}
				for _, note := range nodes[i:end] {
					k.Marks = append(k.Marks, note.Span)
					handled[note.Span] = true
				}
				out = append(out, k)
			} else {
				for _, note := range nodes[i:end] {
					problems[note.Span] = "kunten needs an adjacent base and at most one okurigana followed by one return mark"
				}
				out = append(out, nodes[i:end]...)
			}
			i = end - 1
		}
		return out, nil
	}
	out, err := fold(b.Inlines)
	if err != nil {
		return err
	}
	b.Inlines = out
	p.updatePublishingWarnings(b.Span.Start, handled, problems)
	return nil
}
