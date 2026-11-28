package fumiloom_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	f "github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/document"
)

func TestTransformContract(t *testing.T) {
	setTitle := func(_ context.Context, d *document.Document) ([]document.Diagnostic, error) {
		d.Metadata.Title = "手稿"
		return nil, nil
	}
	warn := func(_ context.Context, d *document.Document) ([]document.Diagnostic, error) {
		if d.Metadata.Title != "手稿" {
			t.Fatal("transform order")
		}
		return []document.Diagnostic{{Severity: "warning", Code: "example-loss", Span: d.Blocks[0].Span}}, nil
	}
	for _, strict := range []bool{false, true} {
		var out bytes.Buffer
		ds, err := f.Convert(context.Background(), strings.NewReader("朝"), &out, f.Options{From: "plaintext", To: "html", Strict: strict, Transforms: []f.Transform{setTitle, warn}})
		if len(ds) != 1 || ds[0].Code != "example-loss" {
			t.Fatal(ds)
		}
		if strict {
			if !errors.Is(err, document.ErrInvalid) || out.Len() != 0 {
				t.Fatal(err, out.String())
			}
		} else if err != nil || !strings.Contains(out.String(), "<title>手稿</title>") {
			t.Fatal(err, out.String())
		}
	}
}
func TestTransformCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	stop := func(context.Context, *document.Document) ([]document.Diagnostic, error) { cancel(); return nil, nil }
	_, err := f.Convert(ctx, strings.NewReader("x"), &out, f.Options{From: "plaintext", To: "epub", Transforms: []f.Transform{stop}})
	if !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Fatal(err, out.Len())
	}
}

func TestHTMLRevisionLoss(t *testing.T) {
	var out bytes.Buffer
	ds, err := f.Convert(context.Background(), strings.NewReader("本文"), &out, f.Options{From: "plaintext", To: "html", Strict: true, Modified: "2026-11-28T00:00:00Z"})
	if !errors.Is(err, document.ErrInvalid) || len(ds) != 1 || ds[0].Code != "metadata-modified-omitted" || out.Len() != 0 {
		t.Fatal(err, ds, out.Len())
	}
}
