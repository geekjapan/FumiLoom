package reader

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/decode"
)

type markupNode struct {
	tag, text string
	soft      bool
	attr      map[string]string
	children  []*markupNode
	span      document.Span
}
type markupReader struct {
	ctx        context.Context
	doc        *document.Document
	ds         []document.Diagnostic
	images     map[string]int
	headingIDs map[int]*markupNode
}

func (p *markupReader) fail(span document.Span, msg string) error {
	p.ds = append(p.ds, document.Diagnostic{Code: "markup-invalid", Severity: "error", Message: msg, Span: span})
	return fmt.Errorf("%w: %s at byte %d", document.ErrInvalid, msg, span.Start)
}
func (p *markupReader) warn(span document.Span, msg string) {
	p.ds = append(p.ds, document.Diagnostic{Code: "markup-loss", Severity: "warning", Message: msg, Span: span})
}

// ReadMarkup imports the bounded, passive HTML or XHTML profile in docs/HTML_INPUT.md.
func ReadMarkup(ctx context.Context, r io.Reader, format, encoding string) (*document.Document, []document.Diagnostic, error) {
	if format != "html" && format != "xhtml" {
		return nil, nil, fmt.Errorf("%w: unsupported markup format", document.ErrInvalid)
	}
	src, ds, err := decode.Read(ctx, r, encoding)
	if err != nil {
		return nil, ds, err
	}
	p := markupReader{ctx: ctx, ds: ds, images: make(map[string]int), headingIDs: make(map[int]*markupNode), doc: &document.Document{SchemaVersion: document.SchemaVersion, Metadata: document.Metadata{Title: "Untitled", Language: "ja"}, Blocks: []document.Block{}}}
	root, err := p.parse(src, format == "html")
	if err == nil {
		p.doc.Blocks, err = p.flow(root.children)
	}
	if err == nil {
		if e := p.doc.ValidateContext(ctx); e != nil {
			if ctx.Err() != nil {
				return nil, p.ds, ctx.Err()
			}
			err = p.fail(root.span, e.Error())
		} else if len(p.headingIDs) > 0 {
			plan := document.PlanNavigation(p.doc)
			for i, anchor := range plan.Anchors {
				start := p.doc.Blocks[i].Span.Start
				if n := p.headingIDs[start]; n != nil && n.attr["id"] == anchor {
					delete(p.headingIDs, start)
				}
			}
			for _, n := range p.headingIDs {
				p.warn(n.span, "source heading anchor changes in generated navigation")
			}
		}
	}
	slices.SortStableFunc(p.ds, func(a, b document.Diagnostic) int { return cmp.Compare(a.Span.Start, b.Span.Start) })
	if err != nil {
		return nil, p.ds, err
	}
	return p.doc, p.ds, ctx.Err()
}

func (p *markupReader) parse(src decode.Source, html bool) (*markupNode, error) {
	dec := xml.NewDecoder(strings.NewReader(src.Text))
	dec.Strict = !html
	if html {
		dec.Entity = xml.HTMLEntity
	}
	for at, r := range src.Text {
		if !document.ValidRune(r) {
			return nil, p.fail(document.Span{Start: src.Offset(at), End: src.Offset(at + utf8.RuneLen(r))}, "invalid markup character")
		}
	}
	root := &markupNode{span: document.Span{Start: src.Offset(0), End: src.Offset(len(src.Text))}}
	stack := []*markupNode{root}
	elements, count := 0, 0
	doctype := false
	for {
		if err := p.ctx.Err(); err != nil {
			return nil, err
		}
		start := int(dec.InputOffset())
		// Bound attribute allocation before handing the complete start tag to encoding/xml.
		if end, ok := markupTagLimit(src.Text, start); !ok {
			return nil, p.fail(document.Span{Start: src.Offset(start), End: src.Offset(end)}, "invalid or oversized start tag")
		}
		tok, err := dec.RawToken()
		end := int(dec.InputOffset())
		span := document.Span{Start: src.Offset(start), End: src.Offset(end)}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, p.fail(span, "malformed markup token")
		}
		parent := stack[len(stack)-1]
		count++
		if count > 3*document.MaxNodes {
			return nil, p.fail(span, "markup token limit")
		}
		switch t := tok.(type) {
		case xml.Directive:
			declaration := string(t)
			if html {
				declaration = strings.ToUpper(declaration)
			}
			expected := "DOCTYPE html"
			if html {
				expected = "DOCTYPE HTML"
			}
			if strings.Join(strings.Fields(declaration), " ") != expected || doctype || elements != 0 {
				return nil, p.fail(span, "unsupported declaration")
			}
			doctype = true
		case xml.ProcInst:
			if html || t.Target != "xml" || start != 0 || !xmlDeclaration.Match(t.Inst) {
				return nil, p.fail(span, "unsupported processing instruction")
			}
		case xml.StartElement:
			elements++
			if len(stack) > document.MaxBlockDepth+document.MaxInlineDepth+6 || elements > document.MaxNodes || len(t.Attr) > 64 {
				return nil, p.fail(span, "markup structure limit")
			}
			tag := t.Name.Local
			if html {
				tag = strings.ToLower(tag)
			}
			if t.Name.Space != "" || !markupName(tag) {
				return nil, p.fail(span, "unsupported element name")
			}
			n := &markupNode{tag: tag, span: span}
			if len(t.Attr) > 0 {
				n.attr = make(map[string]string, len(t.Attr))
			}
			for _, a := range t.Attr {
				name := a.Name.Local
				if a.Name.Space != "" {
					name = a.Name.Space + ":" + name
				}
				if html {
					name = strings.ToLower(name)
				}
				if name != "src" && len(a.Value) > 4096 {
					return nil, p.fail(span, "attribute value limit")
				}
				if _, found := n.attr[name]; found {
					return nil, p.fail(span, "duplicate attribute")
				}
				n.attr[name] = a.Value
			}
			if isHeading(tag) && strings.HasPrefix(n.attr["id"], "heading-") {
				p.headingIDs[n.span.Start] = n
			}
			if err := p.check(n, parent.tag); err != nil {
				return nil, err
			}
			if !html && parent == root && (elements != 1 || tag != "html" || n.attr["xmlns"] != "http://www.w3.org/1999/xhtml") {
				return nil, p.fail(span, "XHTML requires one html root in the XHTML namespace")
			}
			parent.children = append(parent.children, n)
			if parent.tag == "style" {
				return nil, p.fail(span, "style content requires plain text")
			}
			if markupVoid(parent.tag) {
				return nil, p.fail(span, "void element has children")
			}
			if !(html && markupVoid(tag) && !strings.HasSuffix(src.Text[start:end], "/>")) {
				stack = append(stack, n)
			}
		case xml.EndElement:
			tag := t.Name.Local
			if html {
				tag = strings.ToLower(tag)
			}
			if len(stack) == 1 || parent.tag != tag || t.Name.Space != "" {
				return nil, p.fail(span, "unbalanced markup")
			}
			parent.span.End = span.End
			stack = stack[:len(stack)-1]
		case xml.CharData:
			s := string(t)
			if !html && parent == root && strings.Trim(s, " \t\r\n") != "" {
				return nil, p.fail(span, "text outside XHTML root")
			}
			if markupVoid(parent.tag) && s != "" {
				return nil, p.fail(span, "void element has text")
			}
			raw := src.Text[start:end]
			if !strings.HasPrefix(raw, "<![CDATA[") && strings.ContainsAny(raw, "\r\n") && (parent.tag == "p" || len(parent.tag) == 2 && parent.tag[0] == 'h' || !isMarkupBlock(parent.tag) && parent.tag != "" && parent.tag != "style" && parent.tag != "code" && parent.tag != "rt" && parent.tag != "title") {
				for at := 0; at < len(raw); {
					if count >= 3*document.MaxNodes {
						return nil, p.fail(span, "markup token limit")
					}
					e := strings.IndexAny(raw[at:], "\r\n")
					if e < 0 {
						e = len(raw) - at
					}
					endText := at + e
					if at < endText {
						text := raw[at:endText]
						if strings.ContainsRune(text, '&') {
							sub := xml.NewDecoder(strings.NewReader(text))
							sub.Strict = dec.Strict
							sub.Entity = dec.Entity
							t, e := sub.RawToken()
							if e != nil {
								return nil, p.fail(span, "malformed text")
							}
							text = string(t.(xml.CharData))
						}
						parent.children = append(parent.children, &markupNode{text: text, span: document.Span{Start: src.Offset(start + at), End: src.Offset(start + endText)}})
						count++
					}
					at = endText
					if at < len(raw) {
						next := at + 1
						if raw[at] == '\r' && next < len(raw) && raw[next] == '\n' {
							next++
						}
						parent.children = append(parent.children, &markupNode{text: "\n", soft: true, span: document.Span{Start: src.Offset(start + at), End: src.Offset(start + next)}})
						count++
						at = next
					}
				}
			} else if s != "" {
				parent.children = append(parent.children, &markupNode{text: s, span: span})
			}
		}
	}
	if len(stack) != 1 || (!html && elements == 0) {
		return nil, p.fail(root.span, "incomplete markup document")
	}
	return root, nil
}

func markupName(tag string) bool {
	for _, c := range tag {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return tag != ""
}
func markupVoid(tag string) bool {
	switch tag {
	case "meta", "br", "hr", "img", "wbr", "link":
		return true
	}
	return false
}

func (p *markupReader) check(n *markupNode, parent string) error {
	switch n.tag {
	case "script", "iframe", "object", "embed", "form", "input", "button", "textarea", "select", "base", "svg", "math", "audio", "video", "source", "track", "template", "frame", "frameset", "applet":
		return p.fail(n.span, "active or external element outside profile")
	}
	if n.tag == "style" && parent != "head" {
		return p.fail(n.span, "stylesheet outside head")
	}
	bookLink := n.tag == "link" && parent == "head" && n.attr["rel"] == "stylesheet" && n.attr["href"] == "book.css"
	if n.tag == "link" && !bookLink {
		return p.fail(n.span, "external stylesheet outside profile")
	}
	loss := false
	for _, name := range slices.Sorted(maps.Keys(n.attr)) {
		val := n.attr[name]
		switch {
		case strings.HasPrefix(strings.ToLower(name), "on"), name == "srcdoc", name == "srcset", name == "action", name == "formaction", name == "http-equiv", name == "poster", strings.Contains(name, ":") && name != "xml:lang":
			return p.fail(n.span, "active or foreign attribute outside profile")
		case name == "xmlns":
			if val != "http://www.w3.org/1999/xhtml" {
				return p.fail(n.span, "foreign namespace outside profile")
			}
		case name == "href":
			if !bookLink && (n.tag != "a" || !document.ValidLink(val)) {
				return p.fail(n.span, "unsafe link")
			}
		case name == "src":
			if n.tag != "img" || !(strings.HasPrefix(val, "data:image/png;base64,") || strings.HasPrefix(val, "data:image/jpeg;base64,") || document.ValidateResourcePath(val) == nil) {
				return p.fail(n.span, "unsafe image source")
			}
		case name == "id" && (n.tag == "main" && val == "book-start" || isHeading(n.tag) && strings.HasPrefix(val, "heading-")), name == "class" && (n.tag == "span" || markupMode(val) != "" && (n.tag == "html" || n.tag == "p" || n.tag == "figure" || isHeading(n.tag)) || n.tag == "div" && strings.HasPrefix(val, "break-")), (name == "lang" || name == "xml:lang") && n.tag == "html", name == "style" && (n.tag == "p" || isHeading(n.tag) || n.tag == "figure"), bookLink && name == "rel", n.tag == "meta" && (name == "charset" || name == "name" || name == "content"), n.tag == "img" && (name == "alt" || name == "width" || name == "height"), n.tag == "ol" && name == "start", n.tag == "nav" && name == "aria-label":
		default:
			loss = true
		}
	}
	if loss {
		p.warn(n.span, "unsupported attribute omitted")
	}
	return nil
}

// Scan only start tags. Quoted data URIs may fill the input budget; outside quotes
// a bounded number of words and equals signs suffices for the 64-attribute profile.
func markupTagLimit(s string, at int) (int, bool) {
	if at+1 >= len(s) || s[at] != '<' || s[at+1] == '/' || s[at+1] == '!' || s[at+1] == '?' {
		return at, true
	}
	var quote byte
	words, equals := 0, 0
	space := false
	for i := at + 1; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				if i+1 < len(s) && !strings.ContainsRune(" \t\n\r/>", rune(s[i+1])) {
					return i + 1, false
				}
			}
			continue
		}
		switch c {
		case '>':
			return i + 1, true
		case '\'', '"':
			quote = c
		case '=':
			equals++
		case ' ', '\t', '\n', '\r':
			space = true
			continue
		}
		if space {
			words++
			space = false
		}
		if words > 3*64+1 || equals > 64 {
			return i, false
		}
	}
	return len(s), false
}
