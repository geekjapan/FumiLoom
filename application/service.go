// Package application defines the conversion contract shared by FumiLoom transports.
package application

import (
	"context"
	"errors"
	"io"

	"github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/format"
	"github.com/geekjapan/FumiLoom/gaiji"
	"github.com/geekjapan/FumiLoom/internal/contextio"
	"github.com/geekjapan/FumiLoom/resource"
)

var (
	ErrInvalid = errors.New("invalid conversion request")
	ErrLimit   = errors.New("application resource limit exceeded")
)

const (
	MaxArchiveBytes  = 48 << 20
	MaxGaijiMapBytes = 1 << 20
)

// Settings exposes data-only options. Host paths, resolvers and code are absent.
type Settings struct {
	From        string   `json:"from"`
	To          string   `json:"to,omitempty"`
	Encoding    string   `json:"encoding,omitempty"`
	Title       string   `json:"title,omitempty"`
	Authors     []string `json:"authors,omitempty"`
	Language    string   `json:"language,omitempty"`
	Identifier  string   `json:"identifier,omitempty"`
	Modified    string   `json:"modified,omitempty"`
	WritingMode string   `json:"writing_mode,omitempty"`
	Strict      bool     `json:"strict,omitempty"`
	GaijiPolicy string   `json:"gaiji_policy,omitempty"`
	Entry       string   `json:"entry,omitempty"`
	EntryFormat string   `json:"entry_format,omitempty"`
}

func (s Settings) options() fumiloom.Options {
	return fumiloom.Options{From: s.From, To: s.To, Encoding: s.Encoding, Title: s.Title,
		Authors: s.Authors, Language: s.Language, Identifier: s.Identifier, Modified: s.Modified,
		WritingMode: s.WritingMode, Strict: s.Strict, GaijiPolicy: s.GaijiPolicy, Entry: s.Entry, EntryFormat: s.EntryFormat}
}

// Part borrows a stream with a declared byte count. Callers close the stream.
type Part struct {
	Reader io.Reader
	Size   int64
}

type Request struct {
	Options  Settings
	Input    Part
	Assets   map[string]Part
	GaijiMap *Part
}

type Result struct {
	Diagnostics []document.Diagnostic `json:"diagnostics"`
}

type FormatCatalog struct {
	Readers []format.Profile `json:"readers"`
	Writers []format.Profile `json:"writers"`
}

func Formats() FormatCatalog {
	return FormatCatalog{Readers: format.Readers(), Writers: format.Writers()}
}

func validPart(p Part, maxSize int64) error {
	if p.Reader == nil || p.Size < 0 {
		return ErrInvalid
	}
	if p.Size > maxSize {
		return ErrLimit
	}
	return nil
}

func (r Request) Validate() error {
	if err := r.Options.options().Validate(); err != nil {
		return err
	}
	maxInput := int64(document.MaxBytes)
	if r.Options.From == "zip" || r.Options.From == "cbz" {
		maxInput = MaxArchiveBytes
		if len(r.Assets) != 0 {
			return ErrInvalid
		}
	}
	if err := validPart(r.Input, maxInput); err != nil {
		return err
	}
	if len(r.Assets) > document.MaxResources {
		return ErrLimit
	}
	var assetBytes int64
	for name, p := range r.Assets {
		if document.ValidateResourcePath(name) != nil {
			return ErrInvalid
		}
		if err := validPart(p, document.MaxResourceBytes); err != nil {
			return err
		}
		assetBytes += p.Size
	}
	if assetBytes > document.MaxTotalResourceBytes {
		return ErrLimit
	}
	if r.GaijiMap != nil {
		return validPart(*r.GaijiMap, MaxGaijiMapBytes)
	}
	return nil
}

type exactPart struct {
	reader    io.Reader
	remaining int64
}

func (r *exactPart) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.remaining == 0 {
		n, err := r.reader.Read(p[:1])
		if n != 0 {
			return 0, ErrLimit
		}
		return 0, err
	}
	n, err := r.reader.Read(p[:min(int64(len(p)), r.remaining)])
	r.remaining -= int64(n)
	if errors.Is(err, io.EOF) && r.remaining != 0 {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}

func (p Part) open(ctx context.Context) io.Reader {
	return &exactPart{reader: contextio.Reader(ctx, p.Reader), remaining: p.Size}
}

type suppliedAssets map[string]Part

func (s suppliedAssets) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p, ok := s[name]
	if !ok {
		return nil, resource.ErrMissing
	}
	return io.NopCloser(p.open(ctx)), nil
}

func execute(ctx context.Context, r Request, w io.Writer) (Result, error) {
	if err := r.Validate(); err != nil {
		return Result{}, err
	}
	opts := r.Options.options()
	if len(r.Assets) != 0 {
		opts.Resolver = suppliedAssets(r.Assets)
	}
	if r.GaijiMap != nil {
		var err error
		opts.GaijiMap, err = gaiji.Load(ctx, r.GaijiMap.open(ctx))
		if err != nil {
			return Result{}, err
		}
	}
	ds, err := ConvertStream(ctx, r.Input.open(ctx), w, opts)
	return Result{Diagnostics: ds}, err
}

func Validate(ctx context.Context, r Request) (Result, error) {
	r.Options.To = ""
	return execute(ctx, r, nil)
}

func Inspect(ctx context.Context, r Request, w io.Writer) (Result, error) {
	r.Options.To = "json"
	return execute(ctx, r, w)
}

func Convert(ctx context.Context, r Request, w io.Writer) (Result, error) {
	if r.Options.To == "" {
		return Result{}, ErrInvalid
	}
	return execute(ctx, r, w)
}

// ConvertStream is the trusted Go/CLI entry point. The caller owns local file access.
func ConvertStream(ctx context.Context, src io.Reader, dst io.Writer, opts fumiloom.Options) ([]document.Diagnostic, error) {
	return fumiloom.Convert(ctx, src, dst, opts)
}

// BatchFiles is the trusted Go/CLI entry point for M5 file batches.
func BatchFiles(ctx context.Context, jobs []fumiloom.BatchJob, cfg fumiloom.BatchOptions) ([]fumiloom.JobResult, error) {
	return fumiloom.Batch(ctx, jobs, cfg)
}
