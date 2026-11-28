// Inline publishing annotations are resolved after ruby parsing.
package reader

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
)

type inlineStyle uint8

const (
	combine inlineStyle = 1 << iota
	dots
	bold
	horizontal
)

var styleNames = map[string]inlineStyle{"縦中横": combine, "傍点": dots, "太字": bold, "横組み": horizontal}

func applyStyle(node *document.Inline, style inlineStyle) {
	layout := document.InlineLayout{}
	if node.Layout != nil {
		layout = *node.Layout
	}
	if style&combine != 0 {
		layout.Combine = true
	}
	if style&dots != 0 {
		layout.Emphasis = "dot"
	}
	if style&bold != 0 {
		layout.Bold = true
	}
	if style&horizontal != 0 {
		layout.WritingMode = "horizontal"
	}
	node.Layout = &layout
}

func annotation(n document.Inline) string {
	if n.Type == "unknown" && strings.HasPrefix(n.Text, "［＃") && strings.HasSuffix(n.Text, "］") {
		return n.Text[len("［＃") : len(n.Text)-len("］")]
	}
	return ""
}

func pairedStyles(nodes []document.Inline) map[int]inlineStyle {
	var stack []inlineStyle
	var markers []int
	active := map[inlineStyle]int{}
	var valid map[int]inlineStyle
	groupOK := true
	for i, n := range nodes {
		if n.Type == "break" {
			stack, markers = stack[:0], markers[:0]
			clear(active)
			groupOK = true
			continue
		}
		body := annotation(n)
		name, close := strings.CutSuffix(body, "終わり")
		style := styleNames[name]
		if style == 0 {
			continue
		}
		if !close {
			if active[style] > 0 {
				groupOK = false
			}
			stack = append(stack, style)
			active[style]++
		} else {
			if len(stack) == 0 {
				continue
			}
			if active[style] == 0 {
				groupOK = false
				continue
			}
			last := len(stack) - 1
			if stack[last] != style || i > 0 && annotation(nodes[i-1]) == name {
				groupOK = false
			}
			stack = stack[:last]
			active[style]--
		}
		markers = append(markers, i)
		if len(stack) == 0 {
			if groupOK {
				if valid == nil {
					valid = map[int]inlineStyle{}
				}
				for _, j := range markers {
					name := strings.TrimSuffix(annotation(nodes[j]), "終わり")
					valid[j] = styleNames[name]
				}
			}
			markers = markers[:0]
			clear(active)
			groupOK = true
		}
	}
	return valid
}

func reference(body string) (string, inlineStyle) {
	quoted, ok := strings.CutPrefix(body, "「")
	if !ok {
		return "", 0
	}
	for name, style := range styleNames {
		suffix := "」は" + name
		if style == dots {
			suffix = "」に" + name
		}
		if target, ok := strings.CutSuffix(quoted, suffix); ok {
			return target, style
		}
	}
	return "", 0
}

// Resolve a unique adjacent suffix. A ruby is indivisible because its reading
// describes the full base, while ordinary text can be split at a rune boundary.
func (p *parser) applyReference(out *[]document.Inline, start int, target string, style inlineStyle) bool {
	nodes := (*out)[start:]
	if target == "" || len(nodes) == 0 {
		return false
	}
	var text strings.Builder
	for _, node := range nodes {
		text.WriteString(node.Text)
	}
	s := text.String()
	pos := len(s) - len(target)
	if pos < 0 || !strings.HasSuffix(s, target) || strings.Index(s, target) != pos {
		return false
	}
	for i, node := range nodes {
		if pos >= len(node.Text) {
			pos -= len(node.Text)
			continue
		}
		if style == combine && i != len(nodes)-1 {
			return false
		}
		if pos > 0 {
			if node.Type != "text" {
				return false
			}
			decoded := sort.Search(len(p.source.Text)+1, func(j int) bool { return p.source.Offset(j) >= node.Span.Start })
			boundary := p.source.Offset(decoded + pos)
			head := node
			head.Text, head.Span.End = node.Text[:pos], boundary
			node.Text, node.Span.Start = node.Text[pos:], boundary
			at := start + i
			*out = append(*out, document.Inline{})
			copy((*out)[at+2:], (*out)[at+1:])
			(*out)[at], (*out)[at+1] = head, node
			i++
		}
		for j := start + i; j < len(*out); j++ {
			applyStyle(&(*out)[j], style)
		}
		return true
	}
	return false
}

func imageDeclaration(body string) (alt, path string, w, h int, ok bool, err error) {
	body, ok = strings.CutSuffix(body, "）入る")
	if !ok {
		return
	}
	i := strings.LastIndex(body, "（")
	if i < 0 {
		ok = false
		return
	}
	alt = body[:i]
	path, dims, sized := strings.Cut(body[i+len("（"):], "、")
	if err = document.ValidateResourcePath(path); err != nil {
		return
	}
	if strings.TrimSpace(alt) == "" {
		ok = false
		return
	}
	if sized {
		dims, ok = strings.CutPrefix(dims, "横")
		if !ok {
			return
		}
		x, y, found := strings.Cut(dims, "×縦")
		if !found || x == "" || y == "" || strings.Trim(x+y, "0123456789") != "" {
			ok = false
			return
		}
		w, err = strconv.Atoi(x)
		if err == nil {
			h, err = strconv.Atoi(y)
		}
		if err != nil || w < 1 || h < 1 || w > document.MaxImageDimension || h > document.MaxImageDimension || w > document.MaxImagePixels/h {
			return alt, path, 0, 0, false, nil
		}
	}
	return
}

func (p *parser) parsePublishingInline(ctx context.Context, d *document.Document, b *document.Block, resources map[string]int) error {
	hasNote := false
	for _, n := range b.Inlines {
		if annotation(n) != "" {
			hasNote = true
			break
		}
	}
	if !hasNote {
		return nil
	}

	pairs := pairedStyles(b.Inlines)
	handled := map[document.Span]bool{}
	problems := map[document.Span]string{}
	out := make([]document.Inline, 0, len(b.Inlines))
	var active inlineStyle
	start := 0
	combineStart := -1
	for i, n := range b.Inlines {
		if err := ctx.Err(); err != nil {
			return err
		}
		body := annotation(n)
		if style := pairs[i]; style != 0 {
			if style == combine {
				// One IR inline represents one combined box. Keep the opening
				// marker until nested styles and references have been resolved.
				if combineStart < 0 {
					combineStart = len(out)
					if active != 0 {
						applyStyle(&n, active)
					}
					out = append(out, n)
				} else {
					open := out[combineStart]
					if len(out) == combineStart+2 {
						content := out[combineStart+1]
						applyStyle(&content, combine)
						out[combineStart] = content
						out = out[:combineStart+1]
						handled[open.Span], handled[n.Span] = true, true
					} else {
						const reason = "combined text must fit in one inline"
						problems[open.Span], problems[n.Span] = reason, reason
						if active != 0 {
							applyStyle(&n, active)
						}
						out = append(out, n)
					}
					combineStart = -1
				}
			} else {
				active ^= style
				handled[n.Span] = true
			}
			start = len(out)
			continue
		}
		if target, style := reference(body); style != 0 {
			if p.applyReference(&out, start, target, style) {
				handled[n.Span] = true
				start = len(out)
				continue
			}
			problems[n.Span] = "reference needs one adjacent match with intact ruby bases"
			if style == combine {
				problems[n.Span] = "combined text needs a unique adjacent match in one inline"
			}
		} else if styleNames[strings.TrimSuffix(body, "終わり")] != 0 {
			problems[n.Span] = "inline range is empty, unmatched or incorrectly nested"
		}
		if alt, path, w, h, ok, err := imageDeclaration(body); err != nil {
			return p.publishingError(b.Span.Start, n.Span, "invalid-resource-path", "invalid image resource path", handled, problems)
		} else if ok {
			idx, found := resources[path]
			if !found {
				if len(resources) >= document.MaxResources {
					return p.publishingError(b.Span.Start, n.Span, "resource-limit", "image resource count exceeds limit", handled, problems)
				}
				idx = len(d.Resources)
				resources[path] = idx
				d.Resources = append(d.Resources, document.Resource{ID: document.ResourceID(path), Path: path})
			}
			n.Type, n.Text, n.ResourceID, n.Width, n.Height = "image", alt, d.Resources[idx].ID, w, h
			handled[n.Span] = true
		} else if strings.HasSuffix(body, "）入る") {
			problems[n.Span] = "image annotation needs a description and valid optional dimensions"
		}
		if active != 0 && n.Type != "break" {
			applyStyle(&n, active)
		}
		out = append(out, n)
		if n.Type != "text" && n.Type != "ruby" {
			start = len(out)
		}
	}
	b.Inlines = out
	if b.Type == "paragraph" && len(out) == 1 && out[0].Type == "image" {
		b.Type = "image"
	}
	p.updatePublishingWarnings(b.Span.Start, handled, problems)
	return nil
}

func (p *parser) publishingError(start int, span document.Span, code, message string, handled map[document.Span]bool, problems map[document.Span]string) error {
	end := sort.Search(len(p.warnings), func(i int) bool { return p.warnings[i].Span.Start >= span.Start })
	p.warnings = p.warnings[:end]
	p.updatePublishingWarnings(start, handled, problems)
	p.warnings = append(p.warnings, document.Diagnostic{Code: code, Severity: "error", Message: message, Span: span})
	return fmt.Errorf("%w: %s", document.ErrInvalid, message)
}

func (p *parser) updatePublishingWarnings(start int, handled map[document.Span]bool, problems map[document.Span]string) {
	if len(handled)+len(problems) == 0 {
		return
	}
	first := sort.Search(len(p.warnings), func(i int) bool { return p.warnings[i].Span.Start >= start })
	kept := p.warnings[:first]
	for _, diag := range p.warnings[first:] {
		if diag.Code == "unknown-annotation" {
			if handled[diag.Span] {
				continue
			}
			if reason := problems[diag.Span]; reason != "" {
				diag.Code, diag.Message = "invalid-publishing-annotation", reason
			}
		}
		kept = append(kept, diag)
	}
	p.warnings = kept
}
