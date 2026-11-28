package resource

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
)

const maxTotalPixels = 32 << 20

var (
	ErrRoot    = errors.New("image resource root unavailable")
	ErrPath    = errors.New("invalid image resource path")
	ErrMissing = errors.New("image resource missing")
	ErrContent = errors.New("invalid or unsupported image content")
	ErrLimit   = errors.New("image resource limit exceeded")
	ErrIO      = errors.New("image resource I/O failure")
)

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// Resolve replaces resource descriptors atomically after reading each declared image.
func Resolve(ctx context.Context, d *document.Document, resolver Resolver) ([]document.Diagnostic, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d == nil {
		return nil, document.ErrInvalid
	}
	if len(d.Resources) == 0 {
		return nil, nil
	}
	spans, err := referenceSpans(ctx, d)
	if err != nil {
		return failure(location{}, err)
	}
	if len(d.Resources) > document.MaxResources {
		return failure(spans[d.Resources[document.MaxResources].ID], ErrLimit)
	}
	resolved := make([]document.Resource, len(d.Resources))
	remaining := document.MaxTotalResourceBytes
	pixels := maxTotalPixels
	for i, r := range d.Resources {
		data, err := read(ctx, resolver, r, min(remaining, document.MaxResourceBytes))
		if err == nil {
			resolved[i], err = inspect(ctx, r, data, pixels)
		}
		if err != nil {
			return failure(spans[r.ID], err)
		}
		remaining -= len(data)
		pixels -= resolved[i].Width * resolved[i].Height
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d.Resources = resolved
	return nil, nil
}

func read(ctx context.Context, resolver Resolver, r document.Resource, limit int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := document.ValidateResourcePath(r.Path); err != nil {
		return nil, ErrPath
	}
	if mediaType(r.Path) == "" {
		return nil, ErrContent
	}
	if r.Data != nil {
		if len(r.Data) > limit {
			return nil, ErrLimit
		}
		return r.Data, nil
	}
	if resolver == nil {
		return nil, ErrRoot
	}
	stream, err := resolver.Open(ctx, r.Path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %w", ErrMissing, err)
		}
		return nil, err
	}
	if stream == nil {
		return nil, ErrIO
	}
	data, err := io.ReadAll(io.LimitReader(contextReader{ctx, stream}, int64(limit)+1))
	closeErr := stream.Close()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrIO, err)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("%w: %w", ErrIO, closeErr)
	}
	if len(data) > limit {
		return nil, ErrLimit
	}
	return data, nil
}

type location struct {
	span   document.Span
	source string
}

// referenceSpans keeps the first source occurrence of each resource in reading order.
func referenceSpans(ctx context.Context, d *document.Document) (map[string]location, error) {
	spans := make(map[string]location)
	remaining := document.MaxNodes
	var visit func([]document.Inline, int, string) error
	visit = func(nodes []document.Inline, depth int, source string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > document.MaxInlineDepth || len(nodes) > remaining {
			return ErrLimit
		}
		remaining -= len(nodes)
		for _, n := range nodes {
			if (n.Type == "image" || n.Type == "gaiji") && n.ResourceID != "" {
				if _, seen := spans[n.ResourceID]; !seen {
					spans[n.ResourceID] = location{n.Span, source}
				}
			}
			if len(n.Children) > 0 {
				if err := visit(n.Children, depth+1, source); err != nil {
					return err
				}
			}
		}
		return nil
	}
	var blocks func([]document.Block, int, string) error
	blocks = func(bs []document.Block, depth int, parentSource string) error {
		if depth > document.MaxBlockDepth || len(bs) > remaining {
			return ErrLimit
		}
		remaining -= len(bs)
		for _, b := range bs {
			source := parentSource
			if b.Source != "" {
				source = b.Source
			}
			if err := visit(b.Inlines, 1, source); err != nil {
				return err
			}
			if len(b.Children) > 0 {
				if err := blocks(b.Children, depth+1, source); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return spans, blocks(d.Blocks, 1, d.Source)
}

func failure(loc location, err error) ([]document.Diagnostic, error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	var code string
	var kind error
	switch {
	case errors.Is(err, ErrLimit):
		code, kind = "resource-limit", ErrLimit
	case errors.Is(err, ErrPath):
		code, kind = "resource-path", ErrPath
	case errors.Is(err, ErrRoot):
		code, kind = "resource-root", ErrRoot
	case errors.Is(err, ErrMissing):
		code, kind = "resource-missing", ErrMissing
	case errors.Is(err, ErrContent):
		code, kind = "resource-content", ErrContent
	default:
		code, kind = "resource-io", ErrIO
	}
	if !errors.Is(err, kind) {
		err = fmt.Errorf("%w: %w", kind, err)
	}
	if kind != ErrIO {
		err = fmt.Errorf("%w: %w", document.ErrInvalid, err)
	}
	diag := document.Diagnostic{Severity: "error", Code: code, Message: kind.Error(), Span: loc.span, Source: loc.source}
	return []document.Diagnostic{diag}, err
}

// ValidateResolved checks bytes and their descriptors at the public writer boundary.
func ValidateResolved(ctx context.Context, resources []document.Resource) error {
	if len(resources) > document.MaxResources {
		return ErrLimit
	}
	remaining := document.MaxTotalResourceBytes
	pixels := maxTotalPixels
	for _, r := range resources {
		if len(r.Data) > min(remaining, document.MaxResourceBytes) {
			return ErrLimit
		}
		if err := document.ValidateResourcePath(r.Path); err != nil {
			return ErrPath
		}
		want, err := inspect(ctx, r, r.Data, pixels)
		if err != nil {
			return err
		}
		if r.SHA256 == "" {
			return ErrContent
		}
		remaining -= len(r.Data)
		pixels -= want.Width * want.Height
	}
	return ctx.Err()
}

func mediaType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	default:
		return ""
	}
}

func inspect(ctx context.Context, r document.Resource, data []byte, remainingPixels int) (document.Resource, error) {
	var config func(io.Reader) (image.Config, error)
	var decode func(io.Reader) (image.Image, error)
	media := mediaType(r.Path)
	switch media {
	case "image/png":
		config, decode = png.DecodeConfig, png.Decode
	case "image/jpeg":
		config, decode = jpeg.DecodeConfig, jpeg.Decode
	default:
		return r, ErrContent
	}
	input := func() io.Reader { return contextReader{ctx, bytes.NewReader(data)} }
	cfg, err := config(input())
	if err != nil {
		return r, contentError(ctx, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > document.MaxImageDimension || cfg.Height > document.MaxImageDimension || cfg.Width > min(document.MaxImagePixels, remainingPixels)/cfg.Height {
		return r, ErrLimit
	}
	if media == "image/png" {
		err = pngContainer(ctx, data, cfg.Width, cfg.Height)
	} else {
		err = jpegContainer(ctx, data)
	}
	if err != nil {
		return r, contentError(ctx, err)
	}
	im, err := decode(input())
	if err != nil {
		return r, contentError(ctx, err)
	}
	if im.Bounds().Dx() != cfg.Width || im.Bounds().Dy() != cfg.Height {
		return r, ErrContent
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	if r.SHA256 != "" || r.MediaType != "" || r.Width != 0 || r.Height != 0 {
		if r.SHA256 != hash || r.MediaType != media || r.Width != cfg.Width || r.Height != cfg.Height {
			return r, ErrContent
		}
	}
	r.SHA256, r.MediaType, r.Width, r.Height, r.Data = hash, media, cfg.Width, cfg.Height, data
	return r, ctx.Err()
}

func contentError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%w: %w", ErrContent, err)
}
