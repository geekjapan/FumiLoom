// Original stylesheet and markup derived from the IR and public W3C specifications.
package writer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/bookcss"
)

// IR 0.3 introduced book navigation, resources and writing modes.
func hasBookLayout(d *document.Document) bool {
	return d.SchemaVersion == "0.3" || d.SchemaVersion == "0.4" || d.SchemaVersion == "0.5"
}

func advancedStyle(d *document.Document) bool {
	return d.SchemaVersion == "0.4" || d.SchemaVersion == "0.5"
}

func modeClass(mode string) string {
	switch mode {
	case "horizontal":
		return "horizontal-tb"
	case "vertical":
		return "vertical-rl"
	default:
		return ""
	}
}

func writeHead(b *bytes.Buffer, d *document.Document, modern, epub bool) {
	lang := escaped(d.Metadata.Language)
	fmt.Fprintf(b, `<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" lang="%s" xml:lang="%s"`, lang, lang)
	if modern {
		mode := modeClass(d.WritingMode)
		if mode == "" {
			mode = "horizontal-tb"
		}
		fmt.Fprintf(b, ` class="%s"`, mode)
	}
	b.WriteString(`><head><meta charset="utf-8"/>`)
	if modern && epub {
		b.WriteString(`<title>本文</title><link rel="stylesheet" href="book.css"/>`)
	} else {
		fmt.Fprintf(b, "<title>%s</title>", escaped(d.Metadata.Title))
		for _, author := range d.Metadata.Authors {
			fmt.Fprintf(b, `<meta name="author" content="%s"/>`, escaped(author))
		}
		if d.Metadata.Identifier != "" {
			fmt.Fprintf(b, `<meta name="dcterms.identifier" content="%s"/>`, escaped(d.Metadata.Identifier))
		}
		if d.Metadata.Modified != "" {
			fmt.Fprintf(b, `<meta name="dcterms.modified" content="%s"/>`, escaped(d.Metadata.Modified))
		}
		if modern {
			b.WriteString("<style>" + bookcss.Standalone(advancedStyle(d)) + "</style>")
		}
	}
	b.WriteString("</head>")
}

func writeBlockLayout(b *bytes.Buffer, role string, l *document.BlockLayout) {
	if l == nil {
		l = &document.BlockLayout{}
	}
	if classes := strings.TrimSpace(role + " " + modeClass(l.WritingMode)); classes != "" {
		fmt.Fprintf(b, ` class="%s"`, classes)
	}
	var style strings.Builder
	switch role {
	case "preface", "afterword":
		style.WriteString("font-size:0.9em;")
	case "running-head":
		style.WriteString("font-weight:bold;")
	}
	if l.Indent > 0 {
		fmt.Fprintf(&style, "margin-inline-start:%dem;", l.Indent)
	}
	if l.Raise > 0 {
		fmt.Fprintf(&style, "margin-inline-end:%dem;", l.Raise)
	}
	if l.Align != "" {
		fmt.Fprintf(&style, "text-align:%s;", l.Align)
	}
	if style.Len() > 0 {
		fmt.Fprintf(b, ` style="%s"`, style.String())
	}
}

func inlineClasses(l *document.InlineLayout) string {
	var classes []string
	if mode := modeClass(l.WritingMode); mode != "" {
		classes = append(classes, mode)
	}
	if l.Combine {
		classes = append(classes, "combine")
	}
	if l.Bold {
		classes = append(classes, "bold")
	}
	if l.Emphasis == "dot" {
		classes = append(classes, "dot")
	}
	return strings.Join(classes, " ")
}

// Only headings in this publication can be resolved as local link destinations.
func headingTargets(plan document.Navigation, epub bool) map[string]string {
	targets := make(map[string]string, len(plan.Anchors))
	for i, ch := range plan.Chapters {
		for block := ch.Start; block < ch.End; block++ {
			anchor := plan.Anchors[block]
			if anchor == "" {
				continue
			}
			fragment := "#" + anchor
			target := fragment
			if epub {
				target = chapterHref(i) + fragment
			}
			targets[fragment] = target
		}
	}
	return targets
}

func linkTarget(href string, targets map[string]string) string {
	// The document validator already checked the complete URI and its scheme.
	if scheme, _, ok := strings.Cut(href, ":"); ok && (strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")) {
		return href
	}
	return targets[href]
}

func renderPages(ctx context.Context, d *document.Document, plan document.Navigation, ch document.Chapter, epub bool, spreadBoundary int, targets map[string]string) ([]byte, error) {
	var b bytes.Buffer
	page := pageRenderer{buf: &b, ctx: ctx, resources: d.Resources, epub: epub, targets: targets}
	if !epub && len(d.Resources) > 0 {
		imageBytes, err := page.embeddedSize(d.Blocks[ch.Start:ch.End])
		if err != nil {
			return nil, err
		}
		b.Grow(imageBytes)
	}
	modern := hasBookLayout(d)
	writeHead(&b, d, modern, epub)
	if modern && !epub {
		fmt.Fprintf(&b, `<body><nav aria-label="目次">%s</nav><main id="book-start">`+"\n", navigationList(plan, false, d.Metadata.Title))
	} else {
		b.WriteString("<body>\n")
	}
	for i := ch.Start; i < ch.End; i++ {
		if err := page.block(d.Blocks[i], plan.Anchors[i], i == spreadBoundary); err != nil {
			return nil, err
		}
	}
	if modern && !epub {
		b.WriteString("</main>")
	}
	b.WriteString("</body></html>\n")
	return b.Bytes(), nil
}

type pageRenderer struct {
	buf       *bytes.Buffer
	ctx       context.Context
	targets   map[string]string
	resources []document.Resource
	images    map[string]document.Resource
	epub      bool
}

func (p *pageRenderer) block(block document.Block, anchor string, spread bool) error {
	if err := p.ctx.Err(); err != nil {
		return err
	}
	b := p.buf
	tag := "p"
	switch block.Type {
	case "heading":
		tag = fmt.Sprintf("h%d", max(1, block.Level))
	case "image":
		tag = "figure"
	case "boundary":
		fmt.Fprintf(b, `<div class="break-%s"`, block.BreakKind)
		if spread {
			b.WriteString(` hidden="hidden"`)
		}
		b.WriteString("></div>\n")
		return nil
	case "rule":
		b.WriteString("<hr/>\n")
		return nil
	case "code":
		tag = "pre"
	case "list":
		tag = "ul"
		if block.Ordered {
			tag = "ol"
		}
	case "item":
		tag = "li"
	case "quote":
		tag = "blockquote"
	}
	fmt.Fprintf(b, "<%s", tag)
	if anchor != "" {
		fmt.Fprintf(b, ` id="%s"`, anchor)
	}
	if block.Ordered && block.Start != 1 {
		fmt.Fprintf(b, ` start="%d"`, block.Start)
	}
	if block.Layout != nil || block.Role != "" {
		writeBlockLayout(b, block.Role, block.Layout)
	}
	b.WriteByte('>')
	if tag == "pre" {
		b.WriteString("<code>")
	}
	if err := p.inlines(block.Inlines); err != nil {
		return err
	}
	if tag == "pre" {
		b.WriteString("</code>")
	}
	for _, child := range block.Children {
		if err := p.block(child, "", false); err != nil {
			return err
		}
	}
	fmt.Fprintf(b, "</%s>\n", tag)
	return nil
}

func (p *pageRenderer) inlines(inlines []document.Inline) error {
	b := p.buf
	for _, in := range inlines {
		if err := p.ctx.Err(); err != nil {
			return err
		}
		combinedGroup := in.Type == "group" && in.Layout != nil && in.Layout.Combine
		if in.Layout != nil {
			classes := inlineClasses(in.Layout)
			if combinedGroup {
				classes += " combine-group"
			}
			fmt.Fprintf(b, `<span class="%s">`, classes)
			if combinedGroup {
				b.WriteString(`<span class="combine-content">`)
			}
		}
		tag := ""
		switch in.Type {
		case "softbreak":
			b.WriteByte('\n')
		case "emphasis":
			tag = "em"
			b.WriteString("<em>")
		case "strong":
			tag = "strong"
			b.WriteString("<strong>")
		case "code":
			tag = "code"
			fmt.Fprintf(b, "<code>%s", escaped(in.Text))
		case "link":
			if href := linkTarget(in.Href, p.targets); href != "" {
				tag = "a"
				fmt.Fprintf(b, `<a href="%s">`, escaped(href))
			}
		case "ruby":
			b.WriteString("<ruby>")
			xml.EscapeText(b, []byte(in.Text))
		case "warichu":
			b.WriteString(`<span class="warichu">`)
		case "kanbun":
			b.WriteString(`<span class="kanbun"><span class="kanbun-base">`)
		case "break":
			b.WriteString("<br/>")
		case "gaiji", "image":
			if in.Type == "gaiji" && in.Gaiji.Status != "image" {
				xml.EscapeText(b, []byte(in.PlainText()))
			} else {
				p.image(in)
			}
		case "text", "unknown":
			xml.EscapeText(b, []byte(in.Text))
		}
		if len(in.Children) > 0 {
			if err := p.inlines(in.Children); err != nil {
				return err
			}
		}
		switch in.Type {
		case "ruby":
			fmt.Fprintf(b, "<rt>%s</rt></ruby>", escaped(in.Reading))
		case "kanbun":
			b.WriteString("</span>")
			if in.Reading != "" {
				fmt.Fprintf(b, `<span class="okurigana">%s</span>`, escaped(in.Reading))
			}
			if in.Text != "" {
				fmt.Fprintf(b, `<span class="kaeriten">%s</span>`, escaped(in.Text))
			}
			b.WriteString("</span>")
		case "warichu":
			b.WriteString("</span>")
		}
		if tag != "" {
			fmt.Fprintf(b, "</%s>", tag)
		}
		if combinedGroup {
			b.WriteString("</span>")
		}
		if in.Layout != nil {
			b.WriteString("</span>")
		}
	}

	return nil
}

func (p *pageRenderer) resource(id string) document.Resource {
	if p.images == nil {
		p.images = make(map[string]document.Resource, len(p.resources))
		for _, r := range p.resources {
			p.images[r.ID] = r
		}
	}
	return p.images[id]
}

// Count every displayed reference, including repeated uses of one image, before allocating HTML.
func (p *pageRenderer) embeddedSize(blocks []document.Block) (int, error) {
	const limit = 64 << 20
	remaining := limit
	var count func([]document.Inline) error
	count = func(nodes []document.Inline) error {
		for _, in := range nodes {
			if err := p.ctx.Err(); err != nil {
				return err
			}
			if in.ResourceID != "" {
				size := base64.StdEncoding.EncodedLen(len(p.resource(in.ResourceID).Data))
				if size > remaining {
					return fmt.Errorf("%w: embedded HTML image bytes exceed 64 MiB", document.ErrInvalid)
				}
				remaining -= size
			}
			if len(in.Children) > 0 {
				if err := count(in.Children); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for b := range document.WalkBlocks(blocks) {
		if err := count(b.Inlines); err != nil {
			return 0, err
		}
	}
	return limit - remaining, nil
}

func (p *pageRenderer) image(in document.Inline) {
	b := p.buf
	r := p.resource(in.ResourceID)
	b.WriteString("<img")
	if in.Type == "gaiji" {
		if in.Width == 0 {
			b.WriteString(` class="gaiji-image gaiji-default-size"`)
		} else {
			b.WriteString(` class="gaiji-image"`)
		}
	}
	b.WriteString(` src="`)
	if p.epub {
		b.WriteString(resourceHref(r))
	} else {
		fmt.Fprintf(b, "data:%s;base64,", r.MediaType)
		encoder := base64.NewEncoder(base64.StdEncoding, b)
		encoder.Write(r.Data)
		encoder.Close()
	}
	width, height := r.Width, r.Height
	if in.Width != 0 {
		width, height = in.Width, in.Height
	}
	alt := in.Text
	if in.Type == "gaiji" {
		alt = in.PlainText()
	}
	fmt.Fprintf(b, `" alt="%s" width="%d" height="%d"/>`, escaped(alt), width, height)
}

// A br divides its nearest warichu only while it shares that note's inline flow.
func warichuBreaks(nodes []document.Inline, mode, box string) (effective bool, trapped string) {
	for _, in := range nodes {
		if in.Type == "warichu" {
			continue
		}
		kind := box
		if kind == "" {
			switch {
			case in.Layout != nil && in.Layout.Combine && (in.Type == "group" || mode == "vertical"):
				kind = "combine"
			case in.Type == "ruby" || in.Type == "kanbun" || (in.Layout != nil && in.Layout.WritingMode != ""):
				kind = "box"
			}
		}
		if in.Type == "break" {
			if kind != "" {
				return effective, kind
			}
			effective = true
		}
		if len(in.Children) > 0 {
			childBreak, childBox := warichuBreaks(in.Children, mode, kind)
			effective = effective || childBreak
			if childBox != "" {
				return effective, childBox
			}
		}
	}
	return effective, ""
}

// Diagnostics reports format-specific approximations in a validated document in original input byte coordinates.
func Diagnostics(format string, d *document.Document) []document.Diagnostic {
	if d == nil || d.Validate() != nil {
		return nil
	}
	if format == "markdown" || format == "txt" {
		return textDiagnostics(format, d)
	}
	if format != "html" && format != "epub" {
		return nil
	}
	var targets map[string]string
	if d.SchemaVersion == "0.5" {
		targets = headingTargets(document.PlanNavigation(d), false)
	}
	var diagnostics []document.Diagnostic
	var inlineDiagnostics func([]document.Inline, string)
	inlineDiagnostics = func(nodes []document.Inline, parentMode string) {
		for _, in := range nodes {
			if in.Type == "link" && linkTarget(in.Href, targets) == "" {
				diagnostics = append(diagnostics, document.Diagnostic{Code: "FL-W-OUTPUT-LINK", Severity: "warning", Message: "local link destination is unavailable in the publication", Span: in.Span})
			}
			mode := parentMode
			if in.Layout != nil && in.Layout.WritingMode != "" {
				mode = in.Layout.WritingMode
			}
			if in.Type == "group" && in.Layout != nil && in.Layout.Combine {
				mode = "horizontal"
			}
			if in.Type == "warichu" {
				explicit, trapped := warichuBreaks(in.Children, mode, "")
				switch {
				case trapped == "combine":
					diagnostics = append(diagnostics, document.Diagnostic{Code: "FL-W-OUTPUT-WARICHU-COMBINE", Severity: "warning", Message: "warichu division inside a combined glyph box cannot split the note", Span: in.Span})
				case trapped != "":
					diagnostics = append(diagnostics, document.Diagnostic{Code: "FL-W-OUTPUT-WARICHU-BOX", Severity: "warning", Message: "warichu division inside a separate inline formatting context cannot split the note", Span: in.Span})
				case !explicit:
					diagnostics = append(diagnostics, document.Diagnostic{Code: "FL-W-OUTPUT-WARICHU", Severity: "warning", Message: "automatic warichu represented as small inline text", Span: in.Span})
				}
			}
			inlineDiagnostics(in.Children, mode)
		}
	}
	for i := range d.Blocks {
		source := d.Source
		if d.Blocks[i].Source != "" {
			source = d.Blocks[i].Source
		}
		first := len(diagnostics)
		for b := range document.WalkBlocks(d.Blocks[i : i+1]) {
			mode := d.WritingMode
			if b.Layout != nil && b.Layout.WritingMode != "" {
				mode = b.Layout.WritingMode
			}
			if b.Layout != nil && b.Layout.Align == "center" {
				diagnostics = append(diagnostics, document.Diagnostic{Code: "FL-W-OUTPUT-PAGE-CENTER", Severity: "warning", Message: "page centering represented by inline-axis text alignment", Span: b.Span})
			}
			if b.Role == "running-head" {
				diagnostics = append(diagnostics, document.Diagnostic{Code: "FL-W-OUTPUT-RUNNING-HEAD", Severity: "warning", Message: "running head shown once in reading order", Span: b.Span})
			}
			inlineDiagnostics(b.Inlines, mode)
			if b.Type != "boundary" {
				continue
			}
			diag := document.Diagnostic{Severity: "warning", Span: b.Span}
			switch {
			case b.BreakKind == "column":
				diag.Code, diag.Message = "FL-W-OUTPUT-COLUMN", "column boundary represented as a page break"
			case b.BreakKind == "recto" && format == "html":
				diag.Code, diag.Message = "FL-W-OUTPUT-RECTO", "recto boundary represented as a page break"
			default:
				continue
			}
			diagnostics = append(diagnostics, diag)
		}
		for j := first; j < len(diagnostics); j++ {
			diagnostics[j].Source = source
		}
	}

	return diagnostics
}
