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
			b.WriteString("<style>" + bookCSS + ".break-recto { break-before: page; }\n</style>")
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
	modern := d.SchemaVersion == "0.3"
	writeHead(&b, d, modern, epub)
	if modern && !epub {
		fmt.Fprintf(&b, `<body><nav aria-label="目次">%s</nav><main id="book-start">`+"\n", navigationList(plan, false, d.Metadata.Title))
	} else {
		b.WriteString("<body>\n")
	}
	var images map[string]document.Resource
	imageBytes := 0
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
		for _, in := range block.Inlines {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if in.Layout != nil {
				fmt.Fprintf(&b, `<span class="%s">`, inlineClasses(in.Layout))
			}
			switch in.Type {
			case "ruby":
				fmt.Fprintf(&b, "<ruby>%s<rt>%s</rt></ruby>", escaped(in.Text), escaped(in.Reading))
			case "break":
				b.WriteString("<br/>")
			case "image":
				if images == nil {
					images = make(map[string]document.Resource, len(d.Resources))
					for _, r := range d.Resources {
						images[r.ID] = r
					}
				}
				r := images[in.ResourceID]
				b.WriteString(`<img src="`)
				if epub {
					b.WriteString(resourceHref(r))
				} else {
					imageBytes += base64.StdEncoding.EncodedLen(len(r.Data))
					if imageBytes > 64<<20 {
						return nil, fmt.Errorf("%w: embedded HTML image bytes exceed 64 MiB", document.ErrInvalid)
					}
					fmt.Fprintf(&b, "data:%s;base64,", r.MediaType)
					encoder := base64.NewEncoder(base64.StdEncoding, &b)
					encoder.Write(r.Data)
					encoder.Close()
				}
				width, height := r.Width, r.Height
				if in.Width != 0 {
					width, height = in.Width, in.Height
				}
				fmt.Fprintf(&b, `" alt="%s" width="%d" height="%d"/>`, escaped(in.Text), width, height)
			default:
				xml.EscapeText(&b, []byte(in.Text))
			}
			if in.Layout != nil {
				b.WriteString("</span>")
			}
		}
		fmt.Fprintf(&b, "</%s>\n", tag)
	}
	if modern && !epub {
		b.WriteString("</main>")
	}
	b.WriteString("</body></html>\n")
	return b.Bytes(), nil
}

// Diagnostics reports format-specific approximations in original input byte coordinates.
func Diagnostics(format string, d *document.Document) []document.Diagnostic {
	if d == nil || (format != "html" && format != "epub") {
		return nil
	}
	var diagnostics []document.Diagnostic
	for _, b := range d.Blocks {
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
