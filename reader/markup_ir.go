package reader

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/bookcss"
)

var xmlDeclaration = regexp.MustCompile(`^version\s*=\s*(?:"1\.0"|'1\.0')(?:\s+encoding\s*=\s*(?:"[Uu][Tt][Ff]-8"|'[Uu][Tt][Ff]-8'))?(?:\s+standalone\s*=\s*(?:"(?:yes|no)"|'(?:yes|no)'))?\s*$`)

func markupMode(class string) string {
	switch class {
	case "vertical-rl":
		return "vertical"
	case "horizontal-tb":
		return "horizontal"
	}
	return ""
}

func textContent(n *markupNode) string {
	var b strings.Builder
	var walk func(*markupNode)
	walk = func(node *markupNode) {
		b.WriteString(node.text)
		for _, c := range node.children {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func isHeading(tag string) bool {
	return len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6'
}

func isMarkupBlock(tag string) bool {
	switch tag {
	case "html", "head", "body", "nav", "main", "article", "section", "div", "p", "figure", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "blockquote", "pre", "hr":
		return true
	}
	return false
}

func (p *markupReader) flow(nodes []*markupNode) ([]document.Block, error) {
	blocks := []document.Block{}
	var run []document.Inline
	var contents *markupNode
	flush := func() {
		if len(run) == 0 {
			return
		}
		visible := false
		for _, n := range run {
			if n.Type != "text" || strings.Trim(n.Text, " \t\r\n") != "" {
				visible = true
				break
			}
		}
		if visible {
			blocks = append(blocks, document.Block{Type: "paragraph", Span: document.Span{Start: run[0].Span.Start, End: run[len(run)-1].Span.End}, Inlines: run})
		}
		run = nil
	}
	for i, n := range nodes {
		if err := p.ctx.Err(); err != nil {
			return nil, err
		}
		if !isMarkupBlock(n.tag) {
			in, err := p.inline(n)
			if err != nil {
				return nil, err
			}
			run = append(run, in...)
			continue
		}
		flush()
		b := document.Block{Span: n.span, Inlines: []document.Inline{}}
		switch n.tag {
		case "html", "body", "main", "article", "section", "div":
			if n.tag == "html" {
				if lang := n.attr["lang"]; lang != "" {
					p.doc.Metadata.Language = lang
				} else if lang = n.attr["xml:lang"]; lang != "" {
					p.doc.Metadata.Language = lang
				}
				p.doc.WritingMode = markupMode(n.attr["class"])
			}
			if n.tag == "div" && len(n.children) == 0 {
				kind, prefixed := strings.CutPrefix(n.attr["class"], "break-")
				if prefixed && (kind == "page" || kind == "recto" || kind == "column") {
					b.Type = "boundary"
					b.BreakKind = kind
					break
				}
			}
			kids, err := p.flow(n.children)
			if err != nil {
				return nil, err
			}
			if n.tag == "main" && contents != nil {
				if !p.sameContents(contents, kids) {
					extra, e := p.flow(contents.children)
					if e != nil {
						return nil, e
					}
					p.warn(contents.span, "navigation region imported as body content")
					blocks = append(blocks, extra...)
				}
				contents = nil
			}
			blocks = append(blocks, kids...)
			continue
		case "head":
			for _, c := range n.children {
				switch c.tag {
				case "title":
					p.doc.Metadata.Title = textContent(c)
				case "meta":
					switch c.attr["name"] {
					case "author":
						p.doc.Metadata.Authors = append(p.doc.Metadata.Authors, c.attr["content"])
					case "dcterms.identifier":
						p.doc.Metadata.Identifier = c.attr["content"]
					case "dcterms.modified":
						p.doc.Metadata.Modified = c.attr["content"]
					default:
						if c.attr["charset"] == "" {
							p.warn(c.span, "unsupported metadata omitted")
						}
					}
				case "style":
					css := textContent(c)
					if css != bookcss.Standalone(false) && css != bookcss.Standalone(true) {
						p.warn(c.span, "stylesheet omitted")
					}
				case "link":
					p.warn(c.span, "package stylesheet reference omitted")
				case "":
					if strings.TrimSpace(c.text) != "" {
						p.warn(c.span, "head text omitted")
					}
				default:
					p.warn(c.span, "unsupported head element omitted")
				}
			}
			continue
		case "nav":
			if generatedContents(n, nodes[i+1:]) {
				contents = n
				continue
			}
			kids, err := p.flow(n.children)
			if err != nil {
				return nil, err
			}
			p.warn(n.span, "navigation region imported as body content")
			blocks = append(blocks, kids...)
			continue
		case "ul", "ol", "li", "blockquote":
			b.Type = map[string]string{"ul": "list", "ol": "list", "li": "item", "blockquote": "quote"}[n.tag]
			b.Ordered = n.tag == "ol"
			if b.Ordered {
				b.Start = 1
				if s, ok := n.attr["start"]; ok {
					v, e := strconv.Atoi(s)
					if e != nil || v < 0 || v > 999999999 {
						return nil, p.fail(n.span, "ordered list start outside profile")
					}
					b.Start = v
				}
			}
			var err error
			b.Children, err = p.flow(n.children)
			if err != nil {
				return nil, err
			}
		case "pre":
			b.Type = "code"
			cs := n.children
			if len(cs) == 1 && cs[0].tag == "code" {
				cs = cs[0].children
			}
			for _, c := range cs {
				if c.tag != "" {
					return nil, p.fail(c.span, "pre requires plain text")
				}
			}
			if content := textContent(n); len(cs) > 0 && content != "" {
				b.Inlines = append(b.Inlines, document.Inline{Type: "text", Text: content, Span: document.Span{Start: cs[0].span.Start, End: cs[len(cs)-1].span.End}})
			}
		case "hr":
			b.Type = "rule"
		default:
			b.Type = "paragraph"
			if strings.HasPrefix(n.tag, "h") {
				b.Type = "heading"
				b.Level = int(n.tag[1] - '0')
			}
			var err error
			b.Inlines, err = p.inlines(n.children)
			if err != nil {
				return nil, err
			}
			if n.tag == "figure" && len(b.Inlines) == 1 && b.Inlines[0].Type == "image" {
				b.Type = "image"
			}
			b.Layout = p.blockLayout(n)
		}
		blocks = append(blocks, b)
	}
	flush()
	return blocks, nil
}

func (p *markupReader) blockLayout(n *markupNode) *document.BlockLayout {
	l := document.BlockLayout{WritingMode: markupMode(n.attr["class"])}
	loss := false
	for rule := range strings.SplitSeq(n.attr["style"], ";") {
		if rule == "" {
			continue
		}
		k, v, _ := strings.Cut(rule, ":")
		switch {
		case k == "text-align" && v == "end":
			l.Align = "end"
		case (k == "margin-inline-start" || k == "margin-inline-end") && strings.HasSuffix(v, "em"):
			value, e := strconv.Atoi(strings.TrimSuffix(v, "em"))
			if e == nil && value >= 0 && value <= 99 {
				if k == "margin-inline-start" {
					l.Indent = value
				} else {
					l.Raise = value
				}
				continue
			}
			fallthrough
		default:
			loss = true
		}
	}
	if loss {
		p.warn(n.span, "unsupported inline CSS omitted")
	}
	if l == (document.BlockLayout{}) {
		return nil
	}
	return &l
}

func (p *markupReader) inlines(nodes []*markupNode) ([]document.Inline, error) {
	out := []document.Inline{}
	for _, n := range nodes {
		ns, e := p.inline(n)
		if e != nil {
			return nil, e
		}
		out = append(out, ns...)
	}
	return out, nil
}
func (p *markupReader) inline(n *markupNode) ([]document.Inline, error) {
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	in := document.Inline{Span: n.span}
	var err error
	switch n.tag {
	case "":
		in.Type = "text"
		in.Text = n.text
		if n.soft {
			in.Type = "softbreak"
		}
	case "br":
		in.Type = "break"
		in.Text = "\n"
	case "img":
		in, err = p.image(n)
	case "em", "i", "strong", "b", "a", "span":
		in.Type = map[string]string{"em": "emphasis", "i": "emphasis", "strong": "strong", "b": "strong", "a": "link", "span": "group"}[n.tag]
		in.Href = n.attr["href"]
		in.Children, err = p.inlines(n.children)
		if err == nil && len(in.Children) == 0 && n.tag != "a" {
			return nil, nil
		}
		if n.tag == "a" && in.Href == "" {
			return in.Children, err
		}
		if n.tag == "span" {
			l := document.InlineLayout{}
			loss := false
			for _, c := range strings.Fields(n.attr["class"]) {
				switch c {
				case "bold":
					l.Bold = true
				case "dot":
					l.Emphasis = "dot"
				case "combine":
					l.Combine = true
				case "horizontal-tb", "vertical-rl":
					l.WritingMode = markupMode(c)
				case "combine-group", "combine-content":
				case "warichu":
					in.Type = "warichu"
				default:
					loss = true
				}
			}
			if loss {
				p.warn(n.span, "unsupported span class omitted")
			}
			if l != (document.InlineLayout{}) {
				in.Layout = &l
			} else if in.Type == "group" {
				return in.Children, err
			}
		}
	case "code":
		in.Type = "code"
		for _, c := range n.children {
			if c.tag != "" {
				return nil, p.fail(c.span, "inline code requires plain text")
			}
		}
		in.Text = textContent(n)
		if in.Text == "" {
			return nil, nil
		}
	case "ruby":
		in.Type = "ruby"
		base := []*markupNode{}
		rt := false
		for _, c := range n.children {
			switch c.tag {
			case "rt":
				if rt {
					return nil, p.fail(c.span, "multiple ruby readings outside profile")
				}
				rt = true
				for _, r := range c.children {
					if r.tag != "" {
						return nil, p.fail(r.span, "ruby reading requires plain text")
					}
				}
				in.Reading = textContent(c)
			case "rp":
			default:
				if rt {
					return nil, p.fail(c.span, "ruby base follows reading")
				}
				base = append(base, c)
			}
		}
		in.Children, err = p.inlines(base)
		if len(in.Children) == 1 && in.Children[0].Type == "text" {
			in.Text = in.Children[0].Text
			in.Children = nil
		}
	default:
		if isMarkupBlock(n.tag) {
			return nil, p.fail(n.span, "block inside inline content")
		}
		p.warn(n.span, "unsupported inline element flattened")
		return p.inlines(n.children)
	}
	if err != nil {
		return nil, err
	}
	return []document.Inline{in}, nil
}

func (p *markupReader) image(n *markupNode) (document.Inline, error) {
	in := document.Inline{Type: "image", Text: n.attr["alt"], Span: n.span}
	src := n.attr["src"]
	r := document.Resource{Path: src}
	if strings.HasPrefix(src, "data:") {
		prefix, payload, _ := strings.Cut(src, ",")
		ext := "png"
		if prefix == "data:image/jpeg;base64" {
			ext = "jpg"
		}
		data, e := base64.StdEncoding.Strict().DecodeString(payload)
		if e != nil || len(data) == 0 || len(data) > document.MaxResourceBytes {
			return in, p.fail(n.span, "invalid embedded image encoding")
		}
		r.Data = data
		r.Path = fmt.Sprintf("embedded/%x.%s", sha256.Sum256(data), ext)
	} else if document.ValidateResourcePath(src) != nil {
		return in, p.fail(n.span, "invalid image path")
	}
	r.ID = document.ResourceID(r.Path)
	if idx, ok := p.images[r.ID]; ok {
		if (p.doc.Resources[idx].Data == nil) != (r.Data == nil) {
			return in, p.fail(n.span, "image path collides with embedded data")
		}
	} else {
		if len(p.images) >= document.MaxResources {
			return in, p.fail(n.span, "image count limit")
		}
		p.images[r.ID] = len(p.doc.Resources)
		p.doc.Resources = append(p.doc.Resources, r)
	}
	in.ResourceID = r.ID
	for _, name := range []string{"width", "height"} {
		if s, ok := n.attr[name]; ok {
			v, e := strconv.Atoi(s)
			if e != nil || v <= 0 || v > document.MaxImageDimension {
				return in, p.fail(n.span, "invalid image dimensions")
			}
			if name == "width" {
				in.Width = v
			} else {
				in.Height = v
			}
		}
	}
	return in, nil
}

// Standalone output puts its generated heading links immediately before the main book.
func generatedContents(n *markupNode, following []*markupNode) bool {
	if n.attr["aria-label"] != "目次" || len(n.children) != 1 || n.children[0].tag != "ol" {
		return false
	}
	for len(following) > 0 && following[0].tag == "" && strings.TrimSpace(following[0].text) == "" {
		following = following[1:]
	}
	if len(following) == 0 || following[0].tag != "main" || following[0].attr["id"] != "book-start" {
		return false
	}
	var check func(*markupNode) bool
	check = func(list *markupNode) bool {
		for _, item := range list.children {
			if item.tag != "li" || len(item.children) < 1 || len(item.children) > 2 {
				return false
			}
			link := item.children[0]
			href := link.attr["href"]
			if link.tag != "a" || len(link.children) != 1 || link.children[0].tag != "" || !(href == "#book-start" || strings.HasPrefix(href, "#heading-")) {
				return false
			}
			if len(item.children) == 2 && (item.children[1].tag != "ol" || !check(item.children[1])) {
				return false
			}
		}
		return true
	}
	return check(n.children[0])
}

func (p *markupReader) sameContents(n *markupNode, blocks []document.Block) bool {
	plan := document.PlanNavigation(&document.Document{SchemaVersion: document.SchemaVersion, Blocks: blocks})
	toc := plan.TOC
	if len(toc) == 0 || toc[0].Block > 0 {
		toc = append([]document.TOCEntry{{Label: p.doc.Metadata.Title, Anchor: "book-start"}}, toc...)
	}
	var same func(*markupNode, []document.TOCEntry) bool
	same = func(list *markupNode, entries []document.TOCEntry) bool {
		if len(list.children) != len(entries) {
			return false
		}
		for i, item := range list.children {
			entry := entries[i]
			link := item.children[0]
			if link.attr["href"] != "#"+entry.Anchor || link.children[0].text != entry.Label {
				return false
			}
			if len(item.children) == 2 {
				if !same(item.children[1], entry.Children) {
					return false
				}
			} else if len(entry.Children) > 0 {
				return false
			}
		}
		return true
	}
	return same(n.children[0], toc)
}
