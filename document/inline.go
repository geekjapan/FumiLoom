package document

import (
	"context"
	"fmt"
	"strings"
)

type inlineValidation struct {
	ctx                 context.Context
	nodes, bytes, marks int
	legacy, m2, m3, m4  bool
	checkGaiji          bool
	ids                 map[string]bool
}

func (v *inlineValidation) text(s string) bool {
	if len(s) > v.bytes || !validText(s) {
		return false
	}
	v.bytes -= len(s)
	return true
}

func (v *inlineValidation) check(inlines []Inline, parent Span, depth int, insideLink bool) error {
	if depth > MaxInlineDepth || len(inlines) > v.nodes {
		return fmt.Errorf("%w: inline depth or node limit", ErrInvalid)
	}
	v.nodes -= len(inlines)
	prev := parent.Start
	for i, n := range inlines {
		if err := v.ctx.Err(); err != nil {
			return err
		}
		if n.Span.Start < prev || n.Span.End <= n.Span.Start || n.Span.End > parent.End {
			return fmt.Errorf("%w: inline %d span", ErrInvalid, i)
		}
		prev = n.Span.End
		if !v.text(n.Text) || !v.text(n.Reading) || !v.text(n.Href) || (insideLink && n.Type == "link") || !v.validShape(n) {
			return fmt.Errorf("%w: inline %d content", ErrInvalid, i)
		}
		if l := n.Layout; l != nil && (!v.m2 || !validWritingMode(l.WritingMode) || (l.Emphasis != "" && l.Emphasis != "dot")) {
			return fmt.Errorf("%w: inline layout", ErrInvalid)
		}
		if len(n.Marks) > v.marks {
			return fmt.Errorf("%w: inline mark limit", ErrInvalid)
		}
		v.marks -= len(n.Marks)
		start := n.Span.Start
		for _, mark := range n.Marks {
			if mark.Start < start || mark.End <= mark.Start || mark.End > n.Span.End {
				return fmt.Errorf("%w: inline mark span", ErrInvalid)
			}
			start = mark.End
		}
		if n.Children != nil {
			if err := v.check(n.Children, n.Span, depth+1, insideLink || n.Type == "link"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v *inlineValidation) validShape(n Inline) bool {
	compound := n.Type == "group" || n.Type == "warichu" || n.Type == "kanbun" || n.Type == "ruby"
	format := v.m4 && (n.Type == "link" || n.Type == "emphasis" || n.Type == "strong")
	if n.Href != "" && n.Type != "link" {
		return false
	}
	if ((!v.m3 || !compound) && !format) && (n.Children != nil || n.Marks != nil) {
		return false
	}
	if n.Type != "gaiji" && n.Gaiji != nil {
		return false
	}
	gaijiImage := n.Type == "gaiji" && n.Gaiji != nil && n.Gaiji.Status == "image"
	if n.Type == "image" || gaijiImage {
		if !v.m2 || len(n.ResourceID) != 68 || !v.ids[n.ResourceID] || ((n.Width != 0 || n.Height != 0) && !validDimensions(n.Width, n.Height)) {
			return false
		}
	} else if n.ResourceID != "" || n.Width != 0 || n.Height != 0 {
		return false
	}
	switch n.Type {
	case "emphasis", "strong", "link":
		return format && n.Text == "" && n.Reading == "" && (len(n.Children) > 0 || n.Type == "link") && (n.Type != "link" || ValidLink(n.Href))
	case "code":
		return v.m4 && n.Reading == "" && n.Text != ""
	case "softbreak":
		return v.m4 && n.Text == "\n" && n.Reading == ""
	case "image":
		return n.Reading == ""
	case "text", "unknown":
		return n.Text != "" && n.Reading == ""
	case "break":
		return !v.legacy && n.Text == "\n" && n.Reading == ""
	case "ruby":
		return n.Reading != "" && ((n.Children == nil && n.Text != "") || (len(n.Children) > 0 && n.Text == ""))
	case "group", "warichu":
		return v.m3 && len(n.Children) > 0 && n.Text == "" && n.Reading == ""
	case "kanbun":
		return v.m3 && len(n.Children) > 0 && (n.Text != "" || n.Reading != "")
	case "gaiji":
		g := n.Gaiji
		if !v.m3 || g == nil || g.Raw == "" || n.Text != "" || n.Reading != "" {
			return false
		}
		for _, s := range []string{g.Raw, g.Description, g.Code, g.Value, g.Provenance, g.Status} {
			if !v.text(s) {
				return false
			}
		}
		switch g.Status {
		case "resolved":
			v.checkGaiji = true
			return g.Value != "" && g.Provenance != ""
		case "image":
			return g.Provenance != "" && g.Value == ""
		case "preserved":
			v.checkGaiji = true
			return g.Value == ""
		case "unresolved", "ambiguous", "invalid":
			return g.Value == ""
		}
	}
	return false
}

// PlainText returns visible text in reading order for a validated inline, omitting ruby readings.
func (n Inline) PlainText() string {
	if len(n.Children) == 0 && n.Gaiji == nil && n.Type != "kanbun" {
		return n.Text
	}
	var b strings.Builder
	n.writePlainText(&b)
	return b.String()
}

func (n Inline) writePlainText(b *strings.Builder) {
	for _, child := range n.Children {
		child.writePlainText(b)
	}
	if n.Type == "kanbun" {
		b.WriteString(n.Reading)
	}
	if g := n.Gaiji; g != nil {
		switch {
		case g.Status == "resolved":
			b.WriteString(g.Value)
		case g.Status == "image" && g.Description != "":
			b.WriteString(g.Description)
		default:
			b.WriteString(g.Raw)
		}
		return
	}
	b.WriteString(n.Text)
}

func (n Inline) visible() bool {
	if n.Type == "image" || n.Gaiji != nil || strings.TrimSpace(n.Text) != "" || strings.TrimSpace(n.Reading) != "" {
		return true
	}
	for _, child := range n.Children {
		if child.visible() {
			return true
		}
	}
	return false
}
