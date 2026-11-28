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
)

const bookCSS = `.horizontal-tb { writing-mode: horizontal-tb; }
.vertical-rl { writing-mode: vertical-rl; text-orientation: mixed; }
span.horizontal-tb, span.vertical-rl { display: inline-block; }
.combine { text-combine-upright: all; }
.dot { text-emphasis-style: filled dot; }
.bold { font-weight: bold; }
.break-page, .break-column { break-before: page; }
.break-recto { break-before: recto; }
figure { margin: 0; }
img { max-inline-size: 100%; object-fit: contain; }
`

// IR 0.3 introduced book navigation, resources and writing modes.
func hasBookLayout(d *document.Document) bool {
	return d.SchemaVersion == "0.3" || d.SchemaVersion == "0.4"
}

const advancedCSS = `.horizontal-tb { --combine-row: auto; --combine-zoom: 1; --combine-plain-zoom: 1; }
.vertical-rl { --combine-row: 1em; --combine-zoom: 0.6; --combine-plain-zoom: 0.72; }
.combine-group { display: inline-grid; writing-mode: horizontal-tb; white-space: nowrap; line-height: 1; min-width: 1em; grid-template-rows: var(--combine-row); place-items: center; vertical-align: middle; }
.combine-content { zoom: var(--combine-zoom); }
.combine-content:not(:has(ruby)) { zoom: var(--combine-plain-zoom); }
.warichu { display: inline-block; font-size: 50%; line-height: 1; vertical-align: middle; }
.kanbun { display: inline-grid; grid-template-columns: auto auto; grid-template-rows: auto auto; align-items: end; }
.kanbun-base { grid-area: 1 / 1 / 3 / 2; }
.okurigana, .kaeriten { font-size: 50%; line-height: 1; }
.okurigana { grid-area: 1 / 2; }
.kaeriten { grid-area: 2 / 2; }
.gaiji-image { vertical-align: middle; }
.gaiji-default-size { inline-size: 1em; block-size: 1em; }
`

func stylesheet(d *document.Document) string {
	if d.SchemaVersion == "0.4" {
		return bookCSS + advancedCSS
	}
	return bookCSS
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
			b.WriteString("<style>" + stylesheet(d) + ".break-recto { break-before: page; }\n</style>")
		}
	}
	b.WriteString("</head>")
}

func writeBlockLayout(b *bytes.Buffer, l *document.BlockLayout) {
	if mode := modeClass(l.WritingMode); mode != "" {
		fmt.Fprintf(b, ` class="%s"`, mode)
	}
	var style strings.Builder
	if l.Indent > 0 {
		fmt.Fprintf(&style, "margin-inline-start:%dem;", l.Indent)
	}
	if l.Raise > 0 {
		fmt.Fprintf(&style, "margin-inline-end:%dem;", l.Raise)
	}
	if l.Align == "end" {
		style.WriteString("text-align:end;")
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

func renderChapter(ctx context.Context, d *document.Document, plan document.Navigation, ch document.Chapter, spreadBoundary int) ([]byte, error) {
	return renderPages(ctx, d, plan, ch, true, spreadBoundary)
}

func renderPages(ctx context.Context, d *document.Document, plan document.Navigation, ch document.Chapter, epub bool, spreadBoundary int) ([]byte, error) {
	var b bytes.Buffer
	modern := hasBookLayout(d)
	writeHead(&b, d, modern, epub)
	if modern && !epub {
		fmt.Fprintf(&b, `<body><nav aria-label="目次">%s</nav><main id="book-start">`+"\n", navigationList(plan, false, d.Metadata.Title))
	} else {
		b.WriteString("<body>\n")
	}
	page := pageRenderer{buf: &b, ctx: ctx, resources: d.Resources, epub: epub}
	for i := ch.Start; i < ch.End; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		block := d.Blocks[i]
		tag := "p"
		switch block.Type {
		case "heading":
			tag = fmt.Sprintf("h%d", max(1, block.Level))
		case "image":
			tag = "figure"
		case "boundary":
			fmt.Fprintf(&b, `<div class="break-%s"`, block.BreakKind)
			if i == spreadBoundary {
				b.WriteString(` hidden="hidden"`)
			}
			b.WriteString("></div>\n")
			continue
		}
		fmt.Fprintf(&b, "<%s", tag)
		if anchor := plan.Anchors[i]; modern && anchor != "" {
			fmt.Fprintf(&b, ` id="%s"`, anchor)
		}
		if block.Layout != nil {
			writeBlockLayout(&b, block.Layout)
		}
		b.WriteByte('>')
		if err := page.inlines(block.Inlines); err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "</%s>\n", tag)
	}
	if modern && !epub {
		b.WriteString("</main>")
	}
	b.WriteString("</body></html>\n")
	return b.Bytes(), nil
}

type pageRenderer struct {
	buf        *bytes.Buffer
	ctx        context.Context
	resources  []document.Resource
	images     map[string]document.Resource
	imageBytes int
	epub       bool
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
		switch in.Type {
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
			} else if err := p.image(in); err != nil {
				return err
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
		if combinedGroup {
			b.WriteString("</span>")
		}
		if in.Layout != nil {
			b.WriteString("</span>")
		}
	}

	return nil
}

func (p *pageRenderer) image(in document.Inline) error {
	b := p.buf
	if p.images == nil {
		p.images = make(map[string]document.Resource, len(p.resources))
		for _, r := range p.resources {
			p.images[r.ID] = r
		}
	}
	r := p.images[in.ResourceID]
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
		p.imageBytes += base64.StdEncoding.EncodedLen(len(r.Data))
		if p.imageBytes > 64<<20 {
			return fmt.Errorf("%w: embedded HTML image bytes exceed 64 MiB", document.ErrInvalid)
		}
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
	return nil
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
	if (format != "html" && format != "epub") || d.Validate() != nil {
		return nil
	}
	var diagnostics []document.Diagnostic
	var inlineDiagnostics func([]document.Inline, string)
	inlineDiagnostics = func(nodes []document.Inline, parentMode string) {
		for _, in := range nodes {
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
	for _, b := range d.Blocks {
		mode := d.WritingMode
		if b.Layout != nil && b.Layout.WritingMode != "" {
			mode = b.Layout.WritingMode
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
	return diagnostics
}
