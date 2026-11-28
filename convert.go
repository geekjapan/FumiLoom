// Package fumiloom converts annotated text through a shared document model.
package fumiloom

import (
	"context"
	"fmt"
	"io"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/reader"
	"github.com/geekjapan/FumiLoom/writer"
)

// Transform operates on the conversion's private document. It reports any loss
// with a source diagnostic. Returning an error stops the pipeline before output.
type Transform func(context.Context, *document.Document) ([]document.Diagnostic, error)

type Options struct {
	Modified   string // Explicit publication revision in UTC, to the second.
	From       string
	To         string // Empty validates the document without writing.
	Strict     bool
	Transforms []Transform // Applied in slice order.
}

// Convert borrows the streams. The caller controls their lifetime and commits
// file output only after success. A failed stream write can leave a prefix.
func Convert(ctx context.Context, r io.Reader, w io.Writer, opts Options) ([]document.Diagnostic, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch opts.To {
	case "", "html", "epub", "json":
	default:
		return nil, fmt.Errorf("unsupported output format %q", opts.To)
	}
	if r == nil || (opts.To != "" && w == nil) {
		return nil, fmt.Errorf("missing conversion stream")
	}
	d, ds, err := reader.Read(ctx, r, opts.From)
	if err != nil {
		return ds, err
	}
	if opts.Modified != "" {
		d.Metadata.Modified = opts.Modified
		if err := d.Validate(); err != nil {
			return ds, err
		}
	}
	for _, apply := range opts.Transforms {
		if err := ctx.Err(); err != nil {
			return ds, err
		}
		if apply == nil {
			return ds, fmt.Errorf("nil transform")
		}
		extra, err := apply(ctx, d)
		ds = append(ds, extra...)
		if err != nil {
			return ds, err
		}
		if err := d.Validate(); err != nil {
			return ds, err
		}
	}
	if err := d.Validate(); err != nil {
		return ds, err
	}
	if opts.To == "html" && d.Metadata.Modified != "" {
		ds = append(ds, document.Diagnostic{Code: "metadata-modified-omitted", Severity: "warning", Message: "HTML output omits the publication revision time"})
	}
	for _, diag := range ds {
		if diag.Severity == "error" || (opts.Strict && diag.Severity == "warning") {
			return ds, fmt.Errorf("%w: %s", document.ErrInvalid, diag.Code)
		}
	}
	if err := ctx.Err(); err != nil {
		return ds, err
	}
	if opts.To == "" {
		return ds, nil
	}
	return ds, writer.Write(ctx, w, opts.To, d)
}
