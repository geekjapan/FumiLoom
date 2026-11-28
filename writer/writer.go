// Package writer renders a validated document as HTML, EPUB, or IR JSON.
package writer

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"

	"github.com/geekjapan/FumiLoom/document"
)

// Write emits one document. The caller owns the destination and its commit policy.
func Write(ctx context.Context, w io.Writer, format string, d *document.Document) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w == nil || d == nil {
		return errors.New("writer requires a document and destination")
	}
	if err := d.Validate(); err != nil {
		return err
	}
	dst := output{ctx, w}
	switch format {
	case "json":
		return json.NewEncoder(dst).Encode(d)
	case "html", "epub":
		body, err := render(ctx, d)
		if err != nil {
			return err
		}
		if format == "epub" {
			return writeEPUB(dst, d.Metadata, body)
		}
		_, err = dst.Write(body)
		return err
	default:
		return fmt.Errorf("unsupported output format %q", format)
	}
}

type output struct {
	ctx context.Context
	w   io.Writer
}

func (o output) Write(p []byte) (int, error) {
	if err := o.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := o.w.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}

func escaped(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

func render(ctx context.Context, d *document.Document) ([]byte, error) {
	var b bytes.Buffer
	lang := escaped(d.Metadata.Language)
	fmt.Fprintf(&b, `<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" lang="%s" xml:lang="%s"><head><meta charset="utf-8"/><title>%s</title>`, lang, lang, escaped(d.Metadata.Title))
	for _, author := range d.Metadata.Authors {
		fmt.Fprintf(&b, `<meta name="author" content="%s"/>`, escaped(author))
	}
	if d.Metadata.Identifier != "" {
		fmt.Fprintf(&b, `<meta name="dcterms.identifier" content="%s"/>`, escaped(d.Metadata.Identifier))
	}
	if d.Metadata.Modified != "" {
		fmt.Fprintf(&b, `<meta name="dcterms.modified" content="%s"/>`, escaped(d.Metadata.Modified))
	}
	b.WriteString("</head><body>\n")
	for _, block := range d.Blocks {
		tag := "p"
		if block.Type == "heading" {
			tag = fmt.Sprintf("h%d", max(1, block.Level))
		}
		fmt.Fprintf(&b, "<%s>", tag)
		for _, in := range block.Inlines {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			switch in.Type {
			case "ruby":
				fmt.Fprintf(&b, "<ruby>%s<rt>%s</rt></ruby>", escaped(in.Text), escaped(in.Reading))
			case "break":
				b.WriteString("<br/>")
			default:
				xml.EscapeText(&b, []byte(in.Text))
			}
		}
		fmt.Fprintf(&b, "</%s>\n", tag)
	}
	b.WriteString("</body></html>\n")
	return b.Bytes(), nil
}
