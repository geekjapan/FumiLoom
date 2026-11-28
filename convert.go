// Package fumiloom converts annotated text through a shared document model.
package fumiloom

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/gaiji"
	"github.com/geekjapan/FumiLoom/reader"
	"github.com/geekjapan/FumiLoom/resource"
	"github.com/geekjapan/FumiLoom/writer"
)

// Transform operates on the conversion's private document. It reports any loss
// with a source diagnostic. Returning an error stops the pipeline before output.
type Transform func(context.Context, *document.Document) ([]document.Diagnostic, error)

type Options struct {
	GaijiMap    *gaiji.Mapping    // Explicit local character mappings.
	GaijiPolicy string            // Empty selects resolve.
	Encoding    string            // Empty selects UTF-8.
	WritingMode string            // Empty selects horizontal.
	Resolver    resource.Resolver // Explicit authority to read image references.
	Title       string
	Authors     []string // A non-nil list replaces the manuscript authors in order.
	Language    string
	Identifier  string
	Modified    string // Explicit publication revision in UTC, to the second.
	From        string
	To          string // Empty validates the document without writing.
	Strict      bool
	Transforms  []Transform // Applied in slice order.
}

// ErrInvalidOptions identifies invalid conversion options.
var ErrInvalidOptions = errors.New("invalid conversion options")

// ErrStrictWarning identifies a reported warning promoted to a validation error.
var ErrStrictWarning = errors.New("strict warning")

func trimMetadata(value string) string {
	return strings.TrimFunc(value, func(r rune) bool { return document.ValidRune(r) && unicode.IsSpace(r) })
}

func (opts Options) applyMetadata(m *document.Metadata) error {
	if opts.Title != "" {
		m.Title = trimMetadata(opts.Title)
	}
	if opts.Language != "" {
		m.Language = trimMetadata(opts.Language)
	}
	if opts.Identifier != "" {
		m.Identifier = trimMetadata(opts.Identifier)
		if m.Identifier == "" {
			return fmt.Errorf("%w: empty identifier", document.ErrInvalid)
		}
	}
	if opts.Authors != nil {
		if len(opts.Authors) > document.MaxNodes {
			return fmt.Errorf("%w: too many authors", document.ErrInvalid)
		}
		m.Authors = make([]string, len(opts.Authors))
		for i, author := range opts.Authors {
			m.Authors[i] = trimMetadata(author)
		}
	}
	if opts.Modified != "" {
		m.Modified = opts.Modified
	}
	return m.Validate()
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
	if !gaiji.ValidPolicy(opts.GaijiPolicy) {
		return nil, fmt.Errorf("%w: unsupported gaiji policy %q", ErrInvalidOptions, opts.GaijiPolicy)
	}
	mode := opts.WritingMode
	if mode == "" {
		mode = "horizontal"
	}
	if mode != "horizontal" && mode != "vertical" {
		return nil, fmt.Errorf("%w: unsupported writing mode %q", ErrInvalidOptions, mode)
	}
	if r == nil || (opts.To != "" && w == nil) {
		return nil, fmt.Errorf("missing conversion stream")
	}
	d, ds, err := reader.ReadEncoded(ctx, r, opts.From, opts.Encoding)
	if err != nil {
		return ds, err
	}
	d.WritingMode = mode
	if err := opts.applyMetadata(&d.Metadata); err != nil {
		return ds, fmt.Errorf("%w: %w", ErrInvalidOptions, err)
	}
	extra, err := gaiji.Resolve(ctx, d, opts.GaijiMap, opts.GaijiPolicy)
	ds = append(ds, extra...)
	if err != nil {
		return ds, err
	}
	reportValidation := func(err error) ([]document.Diagnostic, error) {
		var failure *document.ValidationError
		if errors.As(err, &failure) {
			ds = append(ds, failure.Diagnostic)
		}
		return ds, err
	}
	recovered, err := d.PreserveSplitGaiji()
	ds = append(ds, recovered...)
	if err != nil {
		return reportValidation(err)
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
			return reportValidation(err)
		}
	}
	extra, err = resource.Resolve(ctx, d, opts.Resolver)
	ds = append(ds, extra...)
	if err != nil {
		return ds, err
	}
	ds = append(ds, writer.Diagnostics(opts.To, d)...)
	for _, diag := range ds {
		if diag.Severity == "error" {
			return ds, fmt.Errorf("%w: %s", document.ErrInvalid, diag.Code)
		}
	}
	if opts.Strict {
		for _, diag := range ds {
			if diag.Severity == "warning" {
				return ds, fmt.Errorf("%w: %w: %s", document.ErrInvalid, ErrStrictWarning, diag.Code)
			}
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
