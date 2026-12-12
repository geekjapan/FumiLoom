// Inline publishing annotations are resolved after ruby parsing.
package reader

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/grapheme"
)

type inlineStyle uint8

const (
	combine inlineStyle = 1 << iota
	dots
	bold
	horizontal
	warichu
)

var styleNames = map[string]inlineStyle{"縦中横": combine, "傍点": dots, "太字": bold, "横組み": horizontal, "割り注": warichu}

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

// Project candidate markers onto the visible text to test both ends of a
// range, including a combining character immediately after its closing note.
func splitClusterMarkers(nodes []document.Inline) map[int]bool {
	type markerPos struct{ node, offset int }
	var text strings.Builder
	var marks []markerPos
	for i, n := range nodes {
		body := annotation(n)
		_, style := reference(body)
		if style != 0 || styleNames[strings.TrimSuffix(body, "終わり")] != 0 {
			marks = append(marks, markerPos{i, text.Len()})
		} else {
			text.WriteString(n.PlainText())
		}
	}
	var invalid map[int]bool
	for start, end := range grapheme.Clusters(text.String()) {
		for len(marks) > 0 && marks[0].offset < end {
			if marks[0].offset > start {
				if invalid == nil {
					invalid = map[int]bool{}
				}
				invalid[marks[0].node] = true
			}
			marks = marks[1:]
		}
		if len(marks) == 0 {
			break
		}
	}
	return invalid
}

func pairedStyles(nodes []document.Inline, split map[int]bool) map[int]inlineStyle {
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
		if split[i] {
			groupOK = false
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
	// A combined box cannot cross the explicit line division of a warichu.
	combineOpen := -1
	insideWarichu, broken := false, false
	for i, n := range nodes {
		switch valid[i] {
		case warichu:
			insideWarichu = !insideWarichu
		case combine:
			if combineOpen < 0 {
				combineOpen, broken = i, false
			} else {
				if broken {
					delete(valid, combineOpen)
					delete(valid, i)
				}
				combineOpen = -1
			}
		default:
			if insideWarichu && combineOpen >= 0 && annotation(n) == "改行" {
				broken = true
			}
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
		if style == warichu {
			continue
		}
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
// describes the full base, while ordinary text can be split only at an extended grapheme boundary.
func (p *parser) applyReference(out *[]document.Inline, start int, target string, style inlineStyle, mark document.Span) bool {
	nodes := (*out)[start:]
	if target == "" || len(nodes) == 0 {
		return false
	}
	var text strings.Builder
	for _, node := range nodes {
		text.WriteString(node.PlainText())
	}
	s := text.String()
	pos := len(s) - len(target)
	if pos < 0 || !strings.HasSuffix(s, target) || strings.Index(s, target) != pos {
		return false
	}
	boundaryOK := false
	for begin := range grapheme.Clusters(s) {
		if begin >= pos {
			boundaryOK = begin == pos
			break
		}
	}
	if !boundaryOK {
		return false
	}
	for i, node := range nodes {
		size := len(node.PlainText())
		if pos >= size {
			pos -= size
			continue
		}
		if pos > 0 {
			if node.Type != "text" {
				return false
			}
			decoded := p.decodedOffset(node.Span.Start)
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
		at := start + i
		if style == combine && at+1 < len(*out) {
			content := append([]document.Inline(nil), (*out)[at:]...)
			group := document.Inline{Type: "group", Children: content, Span: document.Span{Start: content[0].Span.Start, End: mark.End}, Marks: []document.Span{mark}}
			applyStyle(&group, combine)
			*out = append((*out)[:at], group)
			return true
		}
		for j := at; j < len(*out); j++ {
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
	handled := map[document.Span]bool{}
	problems := map[document.Span]string{}
	var marks []document.Span
	if err := p.publishInlines(ctx, d, b, resources, handled, problems, &marks); err != nil {
		return err
	}
	if len(marks) > 0 {
		slices.SortFunc(marks, compareMark)
		retainStyleMarks(b.Inlines, nil, &marks)
	}
	p.updatePublishingWarnings(b.Span.Start, handled, problems)
	return nil
}

func compareMark(a, b document.Span) int { return cmp.Compare(a.Start, b.Start) }

// A flattened leaf keeps its text span. Its containing composite retains the
// source markers in the gaps between children, including forward references.
func retainStyleMarks(nodes []document.Inline, parent *document.Inline, pending *[]document.Span) {
	consume := func(end int) {
		for len(*pending) > 0 && (*pending)[0].End <= end {
			if parent != nil {
				parent.Marks = append(parent.Marks, (*pending)[0])
			}
			*pending = (*pending)[1:]
		}
	}
	for i := range nodes {
		node := &nodes[i]
		consume(node.Span.Start)
		if len(node.Children) > 0 {
			retainStyleMarks(node.Children, node, pending)
		}
	}
	if parent != nil {
		consume(parent.Span.End)
		if len(parent.Marks) > 1 {
			slices.SortFunc(parent.Marks, compareMark)
		}
	}
}

func (p *parser) publishInlines(ctx context.Context, d *document.Document, b *document.Block, resources map[string]int, handled map[document.Span]bool, problems map[document.Span]string, marks *[]document.Span) error {
	for i := range b.Inlines {
		n := &b.Inlines[i]
		if n.Type == "ruby" && len(n.Children) > 0 {
			base := document.Block{Inlines: n.Children, Span: n.Span}
			if err := p.publishInlines(ctx, d, &base, resources, handled, problems, marks); err != nil {
				return err
			}
			n.Children = base.Inlines
		}
	}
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

	split := splitClusterMarkers(b.Inlines)
	pairs := pairedStyles(b.Inlines, split)
	// Each marker consumes a slot, including a reference that splits a text leaf.
	out := b.Inlines[:0]
	var active inlineStyle
	start := 0
	type scope struct {
		index int
		mark  document.Span
	}
	var scopes []scope
	insideWarichu := false
	for i, n := range b.Inlines {
		if err := ctx.Err(); err != nil {
			return err
		}
		body := annotation(n)
		if style := pairs[i]; style != 0 {
			active ^= style
			if style == combine || style == warichu {
				if !strings.HasSuffix(body, "終わり") {
					scopes = append(scopes, scope{len(out), n.Span})
				} else {
					open := scopes[len(scopes)-1]
					scopes = scopes[:len(scopes)-1]
					content := out[open.index:]
					if style == combine && len(content) == 1 {
						applyStyle(&content[0], combine)
						*marks = append(*marks, open.mark, n.Span)
					} else {
						kind := "group"
						if style == warichu {
							kind = "warichu"
						}
						group := document.Inline{Type: kind, Children: append([]document.Inline(nil), content...), Span: document.Span{Start: open.mark.Start, End: n.Span.End}, Marks: []document.Span{open.mark, n.Span}}
						if style == combine {
							applyStyle(&group, combine)
						}
						out = append(out[:open.index], group)
					}
				}
				if style == warichu {
					insideWarichu = !insideWarichu
				}
			} else {
				*marks = append(*marks, n.Span)
			}
			handled[n.Span] = true
			start = len(out)
			continue
		}
		if insideWarichu && body == "改行" {
			n.Type, n.Text = "break", "\n"
			handled[n.Span] = true
		}
		if target, style := reference(body); style != 0 {
			if active&style == 0 && !split[i] && p.applyReference(&out, start, target, style, n.Span) {
				handled[n.Span] = true
				last := out[len(out)-1]
				if last.Type != "group" || len(last.Marks) == 0 || last.Marks[len(last.Marks)-1] != n.Span {
					*marks = append(*marks, n.Span)
				}
				start = len(out)
				continue
			}
			problems[n.Span] = "reference needs one adjacent match with intact ruby bases"
			if active&style != 0 {
				problems[n.Span] = "reference repeats the style of its enclosing range"
			} else if style == combine {
				problems[n.Span] = "combined text needs a unique adjacent match with intact graphemes and ruby bases"
			}
		} else if styleNames[strings.TrimSuffix(body, "終わり")] != 0 {
			problems[n.Span] = "inline range is empty, unmatched or incorrectly nested"
		}
		if alt, path, w, h, ok, err := imageDeclaration(body); err != nil {
			return p.publishingError(b.Span.Start, n.Span, "invalid-resource-path", "invalid image resource path", handled, problems)
		} else if ok {
			if p.webNovel && alt == "表紙" && n.Span == b.Span && b.Type == "paragraph" {
				if p.hasCover {
					problems[n.Span] = "only one cover image is allowed"
					out = append(out, n)
					continue
				}
				p.hasCover = true
				b.Role = "cover"
			}
			id, ok := addResource(path, d, resources)
			if !ok {
				return p.publishingError(b.Span.Start, n.Span, "resource-limit", "image resource count exceeds limit", handled, problems)
			}
			n.Type, n.Text, n.ResourceID, n.Width, n.Height = "image", alt, id, w, h
			handled[n.Span] = true
		} else if strings.HasSuffix(body, "）入る") {
			problems[n.Span] = "image annotation needs a description and valid optional dimensions"
		}
		if leafStyle := active &^ (combine | warichu); leafStyle != 0 && n.Type != "break" {
			applyStyle(&n, leafStyle)
		}
		out = append(out, n)
		if n.Type != "text" && n.Type != "ruby" {
			start = len(out)
		}
	}
	clear(b.Inlines[len(out):])
	b.Inlines = out
	if b.Type == "paragraph" && len(out) == 1 && out[0].Type == "image" {
		b.Type = "image"
	}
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
