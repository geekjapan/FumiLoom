// Package writer renders a validated document as HTML, EPUB, IR JSON, Markdown, or plain text.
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
	"github.com/geekjapan/FumiLoom/resource"
)

// Write emits one document. The caller owns the destination and its commit policy.
func Write(ctx context.Context, w io.Writer, format string, d *document.Document) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w == nil || d == nil {
		return errors.New("writer requires a document and destination")
	}
	if err := d.ValidateContext(ctx); err != nil {
		return err
	}
	dst := output{ctx, w}
	if format == "markdown" || format == "txt" {
		return writeText(ctx, dst, format, d)
	}
	plan := document.PlanNavigation(d)
	switch format {
	case "json":
		for _, r := range d.Resources {
			if r.MediaType == "" {
				return fmt.Errorf("%w: JSON requires resolved resource descriptors", document.ErrInvalid)
			}
		}
		if hasBookLayout(d) {
			return json.NewEncoder(dst).Encode(struct {
				*document.Document
				Navigation document.Navigation `json:"navigation"`
			}{d, plan})
		}
		return json.NewEncoder(dst).Encode(d)
	case "html", "epub":
		if err := resource.ValidateResolved(ctx, d.Resources); err != nil {
			return err
		}
		if format == "epub" {
			return writeEPUB(dst, d, plan)
		}
		body, err := renderPages(ctx, d, plan, document.Chapter{Start: 0, End: len(d.Blocks)}, false, -1, headingTargets(plan, false))
		if err != nil {
			return err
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
	if err == nil {
		err = o.ctx.Err()
	}
	return n, err
}

func escaped(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}
