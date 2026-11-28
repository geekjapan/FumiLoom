package archiveinput

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/resource"
)

func digit(c byte) bool { return '0' <= c && c <= '9' }

func natural(a, b string) int {
	for len(a) > 0 && len(b) > 0 {
		if digit(a[0]) && digit(b[0]) {
			i, j := 1, 1
			for i < len(a) && digit(a[i]) {
				i++
			}
			for j < len(b) && digit(b[j]) {
				j++
			}
			left, right := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(left) != len(right) {
				return len(left) - len(right)
			}
			if c := strings.Compare(left, right); c != 0 {
				return c
			}
			if i != j {
				return i - j
			}
			a, b = a[i:], b[j:]
			continue
		}
		if a[0] != b[0] {
			return int(a[0]) - int(b[0])
		}
		a, b = a[1:], b[1:]
	}
	return len(a) - len(b)
}

// CBZ builds a reading sequence of image members. The pipeline resolves their content.
func (a *Archive) CBZ(ctx context.Context) (*document.Document, resource.Resolver, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if a == nil || len(a.files) == 0 || len(a.files) > document.MaxResources {
		return nil, nil, invalid("comic image count")
	}
	names := make([]string, 0, len(a.files))
	for name := range a.files {
		names = append(names, name)
	}
	slices.SortFunc(names, natural)
	d := &document.Document{SchemaVersion: document.SchemaVersion, Metadata: document.Metadata{Title: "Untitled", Language: "ja"}}
	for i, name := range names {
		switch strings.ToLower(path.Ext(name)) {
		case ".png", ".jpg", ".jpeg":
		default:
			return nil, nil, invalid("comic member type")
		}
		if len(a.files[name]) == 0 {
			return nil, nil, invalid("empty comic image")
		}
		if i > 0 {
			d.Blocks = append(d.Blocks, document.Block{Type: "boundary", BreakKind: "page", Source: name, Inlines: []document.Inline{}})
		}
		id := document.ResourceID(name)
		span := document.Span{End: len(a.files[name])}
		d.Resources = append(d.Resources, document.Resource{Path: name, ID: id})
		d.Blocks = append(d.Blocks, document.Block{Type: "image", Source: name, Span: span, Inlines: []document.Inline{{Type: "image", Text: name, ResourceID: id, Span: span}}})
	}
	return d, resolver{a, "."}, nil
}
