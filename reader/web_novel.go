package reader

import (
	"context"
	"slices"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
)

func standalone(b document.Block) string {
	if b.Type == "paragraph" && len(b.Inlines) == 1 && b.Span == b.Inlines[0].Span {
		return annotation(b.Inlines[0])
	}
	return ""
}

func runningHead(nodes []document.Inline) bool {
	if len(nodes) < 3 || annotation(nodes[0]) != "ここから柱" || annotation(nodes[len(nodes)-1]) != "ここで柱終わり" {
		return false
	}
	for _, n := range nodes[1 : len(nodes)-1] {
		switch annotation(n) {
		case "ここから柱", "ここで柱終わり", "ここから前書き", "ここで前書き終わり", "ここから後書き", "ここで後書き終わり":
			return false
		}
	}
	return true
}

func (p *parser) webNovelBlocks(ctx context.Context, d *document.Document) error {
	handled := make(map[document.Span]bool)
	blocks := d.Blocks
	for i := range blocks {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := &blocks[i]
		nodes := b.Inlines
		if standalone(*b) == "区切り線" && b.Layout == nil {
			handled[b.Span] = true
			b.Type, b.Inlines = "rule", nil
			continue
		}
		if b.Type == "paragraph" && runningHead(nodes) {
			handled[nodes[0].Span], handled[nodes[len(nodes)-1].Span] = true, true
			b.Role, b.Inlines = "running-head", nodes[1:len(nodes)-1]
		}
	}
	for i := 1; i < len(blocks); i++ {
		mark, b := &blocks[i-1], &blocks[i]
		if standalone(*mark) != "ページの左右中央" || (b.Type != "paragraph" && b.Type != "heading") ||
			len(b.Inlines) == 0 || b.Inlines[0].Type == "unknown" || (b.Layout != nil && b.Layout.Align != "") {
			continue
		}
		if b.Layout == nil {
			b.Layout = &document.BlockLayout{}
		}
		b.Layout.Align = "center"
		handled[mark.Span] = true
		b.Span.Start = mark.Span.Start
		mark.Type = ""
	}
	blocks = slices.DeleteFunc(blocks, func(b document.Block) bool { return b.Type == "" })
	var start, depth int
	var role, closeName string
	for i := range blocks {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := &blocks[i]
		nodes := b.Inlines
		for j, n := range nodes {
			name := annotation(n)
			switch name {
			case "ここから前書き", "ここから後書き":
				depth++
				role = ""
				if depth != 1 || b.Type != "paragraph" || j != len(nodes)-1 || n.Span.End != b.Span.End {
					continue
				}
				start = i
				if name == "ここから後書き" && (j > 0 || b.Span == n.Span) {
					role, closeName = "afterword", "ここで後書き終わり"
				} else if standalone(*b) == "ここから前書き" {
					role, closeName = "preface", "ここで前書き終わり"
				}
			case "ここで前書き終わり", "ここで後書き終わり":
				if depth == 0 {
					continue
				}
				depth--
				if depth == 0 && role != "" && name == closeName && standalone(*b) == name {
					foldSection(blocks[start:i+1], role, handled)
				}
			}
		}
	}
	d.Blocks = slices.DeleteFunc(blocks, func(b document.Block) bool { return b.Type == "" })
	p.updatePublishingWarnings(0, handled, nil)
	return nil
}

func foldSection(section []document.Block, role string, handled map[document.Span]bool) {
	body := section[1 : len(section)-1]
	hasContent := false
	for _, b := range body {
		if b.Type != "paragraph" || b.Role != "" {
			return
		}
		for _, n := range b.Inlines {
			hasContent = hasContent || n.Type != "text" || strings.TrimSpace(n.Text) != ""
		}
	}
	if !hasContent {
		return
	}
	open, close := &section[0], &section[len(section)-1]
	last := len(open.Inlines) - 1
	mark := open.Inlines[last].Span
	handled[mark], handled[close.Span] = true, true
	open.Inlines = open.Inlines[:last]
	open.Span.End = mark.Start
	if last == 0 {
		open.Type = ""
	}
	close.Type = ""
	for i := range body {
		body[i].Role = role
	}
	body[0].Span.Start = mark.Start
	body[len(body)-1].Span.End = close.Span.End
}
