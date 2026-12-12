// Package fumiloom converts annotated text through a shared document model.
package fumiloom

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/geekjapan/FumiLoom/archiveinput"
	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/format"
	"github.com/geekjapan/FumiLoom/gaiji"
	"github.com/geekjapan/FumiLoom/internal/contextio"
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
	Encoding    string            // Empty selects UTF-8 for standalone text. ZIP requires an explicit value.
	WritingMode string            // Empty preserves a saved mode or uses the reader default.
	Resolver    resource.Resolver // Explicit authority to read image references.
	Title       string
	Authors     []string // A non-nil list replaces the manuscript authors in order.
	Language    string
	Identifier  string
	Modified    string // Explicit publication revision in UTC, to the second.
	Entry       string // Manuscript path within a ZIP.
	EntryFormat string // Explicit reader for the ZIP manuscript.
	From        string
	To          string // Empty validates the document without writing.
	Strict      bool
	WebNovel    bool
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

// ValidateFormats checks format and archive options before any input is opened.
func (opts Options) ValidateFormats() error {
	if opts.To != "" {
		if _, ok := format.LookupWriter(opts.To); !ok {
			return fmt.Errorf("%w: unsupported output format %q", ErrInvalidOptions, opts.To)
		}
	}
	profile, ok := format.LookupReader(opts.From)
	if !ok {
		return fmt.Errorf("%w: unsupported input format %q", ErrInvalidOptions, opts.From)
	}
	if (opts.From == "zip" || opts.From == "cbz") && opts.Resolver != nil {
		return fmt.Errorf("%w: archives use only embedded resources", ErrInvalidOptions)
	}
	if opts.From == "zip" {
		profile, ok = format.LookupReader(opts.EntryFormat)
		if !ok || opts.EntryFormat == "zip" || opts.EntryFormat == "cbz" || opts.Entry == "" || opts.Encoding == "" {
			return fmt.Errorf("%w: zip requires entry, manuscript format and encoding", ErrInvalidOptions)
		}
	} else if opts.Entry != "" || opts.EntryFormat != "" {
		return fmt.Errorf("%w: entry options require zip", ErrInvalidOptions)
	}
	if opts.WebNovel && profile.ID != "aozora" {
		return fmt.Errorf("%w: --web-novel requires aozora input", ErrInvalidOptions)
	}
	if opts.Encoding != "" && !slices.Contains(profile.Encodings, opts.Encoding) {
		return fmt.Errorf("%w: unsupported encoding %q for %s", ErrInvalidOptions, opts.Encoding, profile.ID)
	}
	return nil
}

// Validate checks explicit settings without opening an input or calling a transform.
func (opts Options) Validate() error {
	if err := opts.ValidateFormats(); err != nil {
		return err
	}
	if !gaiji.ValidPolicy(opts.GaijiPolicy) {
		return fmt.Errorf("%w: unsupported gaiji policy %q", ErrInvalidOptions, opts.GaijiPolicy)
	}
	if mode := opts.WritingMode; mode != "" && mode != "horizontal" && mode != "vertical" {
		return fmt.Errorf("%w: unsupported writing mode %q", ErrInvalidOptions, mode)
	}
	for _, transform := range opts.Transforms {
		if transform == nil {
			return fmt.Errorf("%w: nil transform", ErrInvalidOptions)
		}
	}
	if opts.Title != "" || opts.Language != "" || opts.Authors != nil || opts.Identifier != "" || opts.Modified != "" {
		// Supply the smallest valid inherited title and language until the reader supplies its metadata.
		if err := opts.applyMetadata(&document.Metadata{Title: "x", Language: "ja"}); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidOptions, err)
		}
	}
	return nil
}

// Convert borrows the streams. The caller controls their lifetime and commits
// file output only after success. A failed stream write can leave a prefix.
func Convert(ctx context.Context, r io.Reader, w io.Writer, opts Options) ([]document.Diagnostic, error) {
	ds, err := convert(ctx, r, w, opts)
	if code := contextio.ErrorCode(err); code != "" {
		ds = append(ds, document.Diagnostic{Severity: "error", Code: code, Message: err.Error()})
	}
	return ds, err
}

func convert(ctx context.Context, r io.Reader, w io.Writer, opts Options) ([]document.Diagnostic, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	mode := opts.WritingMode
	if r == nil || (opts.To != "" && w == nil) {
		return nil, fmt.Errorf("missing conversion stream")
	}
	sourceFormat := opts.From
	var d *document.Document
	var ds []document.Diagnostic
	var err error
	if opts.From == "zip" || opts.From == "cbz" {
		archive, err := archiveinput.Read(ctx, r)
		if err != nil {
			return nil, err
		}
		if opts.From == "cbz" {
			d, opts.Resolver, err = archive.CBZ(ctx)
		} else {
			sourceFormat = opts.EntryFormat
			r, opts.Resolver, err = archive.Manuscript(ctx, opts.Entry)
		}
		if err != nil {
			return nil, err
		}
	}
	if d == nil {
		if opts.WebNovel {
			d, ds, err = reader.ReadWebNovel(ctx, r, opts.Encoding)
		} else {
			d, ds, err = reader.ReadEncoded(ctx, r, sourceFormat, opts.Encoding)
		}
		if opts.From == "zip" {
			for i := range ds {
				if ds[i].Source == "" && (sourceFormat != "json" || err != nil) {
					ds[i].Source = opts.Entry
				}
			}
			if d != nil && sourceFormat != "json" {
				d.Source, d.SchemaVersion = opts.Entry, document.SchemaVersion
			}
		}
		if err != nil {
			return ds, err
		}
	}
	if mode != "" {
		d.WritingMode = mode
	} else if sourceFormat != "json" && d.WritingMode == "" {
		d.WritingMode = "horizontal"
	}
	if sourceFormat == "json" {
		if mode != "" && (d.SchemaVersion == "0.1" || d.SchemaVersion == "0.2") {
			d.SchemaVersion = "0.3"
		} else if d.SchemaVersion == "0.1" && (len(opts.Authors) > 0 || opts.Identifier != "") {
			d.SchemaVersion = "0.2"
		}
	}
	if err := opts.applyMetadata(&d.Metadata); err != nil {
		return ds, fmt.Errorf("%w: %w", ErrInvalidOptions, err)
	}
	addDiagnostics := func(items []document.Diagnostic) {
		for _, diag := range items {
			if diag.Source == "" {
				diag.Source = d.Source
			}
			ds = append(ds, diag)
		}
	}
	if sourceFormat != "json" || opts.GaijiPolicy != "" || opts.GaijiMap != nil {
		if sourceFormat == "json" {
			// Explicit resolution supersedes the saved external character statuses.
			ds = slices.DeleteFunc(ds, func(diag document.Diagnostic) bool {
				return strings.HasPrefix(diag.Code, "gaiji-") || strings.HasPrefix(diag.Code, "ivs-")
			})
		}
		extra, err := gaiji.Resolve(ctx, d, opts.GaijiMap, opts.GaijiPolicy)
		addDiagnostics(extra)
		if err != nil {
			return ds, err
		}
	}
	reportValidation := func(err error) ([]document.Diagnostic, error) {
		var failure *document.ValidationError
		if errors.As(err, &failure) {
			addDiagnostics([]document.Diagnostic{failure.Diagnostic})
		}
		return ds, err
	}
	recovered, err := d.PreserveSplitGaijiContext(ctx)
	addDiagnostics(recovered)
	if err != nil {
		return reportValidation(err)
	}
	for _, apply := range opts.Transforms {
		if err := ctx.Err(); err != nil {
			return ds, err
		}
		if apply == nil {
			return ds, fmt.Errorf("%w: nil transform", ErrInvalidOptions)
		}
		extra, err := apply(ctx, d)
		addDiagnostics(extra)
		if err != nil {
			return ds, err
		}
		if err := d.ValidateContext(ctx); err != nil {
			return reportValidation(err)
		}
	}
	extra, err := resource.Resolve(ctx, d, opts.Resolver)
	addDiagnostics(extra)
	if err != nil {
		return ds, err
	}
	addDiagnostics(writer.Diagnostics(opts.To, d))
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
