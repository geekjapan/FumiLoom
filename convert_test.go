package fumiloom_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	f "github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/gaiji"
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

func TestReportedRevisionLoss(t *testing.T) {
	omitRevision := func(_ context.Context, d *document.Document) ([]document.Diagnostic, error) {
		d.Metadata.Modified = ""
		return []document.Diagnostic{{Code: "metadata-modified-omitted", Severity: "warning"}}, nil
	}
	var out bytes.Buffer
	ds, err := f.Convert(context.Background(), strings.NewReader("本文"), &out, f.Options{From: "plaintext", To: "html", Strict: true, Modified: "2026-11-28T00:00:00Z", Transforms: []f.Transform{omitRevision}})
	if !errors.Is(err, document.ErrInvalid) || len(ds) != 1 || ds[0].Code != "metadata-modified-omitted" || out.Len() != 0 {
		t.Fatal(err, ds, out.Len())
	}
}

func TestHTMLRevisionPreserved(t *testing.T) {
	const modified = "2026-11-28T00:00:00Z"
	var out bytes.Buffer
	ds, err := f.Convert(context.Background(), strings.NewReader("本文"), &out, f.Options{From: "plaintext", To: "html", Strict: true, Modified: modified})
	if err != nil || len(ds) != 0 || !strings.Contains(out.String(), modified) || !strings.Contains(out.String(), "dcterms.modified") {
		t.Fatal(err, ds, out.String())
	}
}

func TestBibliographicPrecedence(t *testing.T) {
	const manuscript = "#!fumiloom\ntitle: from header\nauthor: previous\nlanguage: en\nidentifier: my-book\n#!end\n本文"
	for _, authors := range [][]string{nil, {}, {"  first ", "second"}} {
		var out bytes.Buffer
		opts := f.Options{From: "plaintext", To: "json", Title: " explicit ", Authors: authors, Strict: true}
		ds, err := f.Convert(context.Background(), strings.NewReader(manuscript), &out, opts)
		if err != nil || len(ds) != 0 {
			t.Fatal(err, ds)
		}
		var d document.Document
		if err := json.Unmarshal(out.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		want := []string{"first", "second"}
		if authors == nil {
			want = []string{"previous"}
		} else if len(authors) == 0 {
			want = nil
		} else if authors[0] != "  first " {
			t.Fatal("conversion mutated caller's authors")
		}
		if d.Metadata.Title != "explicit" || !slices.Equal(d.Metadata.Authors, want) || d.Metadata.Language != "en" || d.Metadata.Identifier != "my-book" {
			t.Fatal(d.Metadata)
		}
	}
}

type unexpectedImageOpen struct{ t *testing.T }

func (r unexpectedImageOpen) Open(_ context.Context, path string) (io.ReadCloser, error) {
	r.t.Fatalf("resolver received unsafe path %q", path)
	return nil, nil
}

func TestTransformResourcePathCheckedBeforeOutput(t *testing.T) {
	changePath := func(_ context.Context, d *document.Document) ([]document.Diagnostic, error) {
		d.Resources[0].Path = "../outside.png"
		d.Resources[0].ID = document.ResourceID(d.Resources[0].Path)
		d.Blocks[0].Inlines[0].ResourceID = d.Resources[0].ID
		return nil, nil
	}
	var out bytes.Buffer
	_, err := f.Convert(context.Background(), strings.NewReader("［＃試験画像（assets/test.png）入る］"), &out, f.Options{
		From: "aozora", To: "json", Resolver: unexpectedImageOpen{t}, Transforms: []f.Transform{changePath},
	})
	if !errors.Is(err, document.ErrInvalid) || out.Len() != 0 {
		t.Fatalf("transform resource traversal: err=%v output=%q", err, out.String())
	}
}

func TestWritingMode(t *testing.T) {
	for _, mode := range []string{"", "horizontal", "vertical", "auto"} {
		var out bytes.Buffer
		_, err := f.Convert(context.Background(), strings.NewReader("朝"), &out, f.Options{
			From: "plaintext", To: "json", WritingMode: mode,
		})
		if mode == "auto" {
			if !errors.Is(err, f.ErrInvalidOptions) || out.Len() != 0 {
				t.Fatalf("unsupported mode: err=%v output=%q", err, out.String())
			}
			continue
		}
		var doc document.Document
		if err != nil || json.Unmarshal(out.Bytes(), &doc) != nil {
			t.Fatal(err, out.String())
		}
		want := mode
		if want == "" {
			want = "horizontal"
		}
		if doc.WritingMode != want {
			t.Fatalf("mode %q: got %q want %q", mode, doc.WritingMode, want)
		}
	}
}

func TestGaijiConversion(t *testing.T) {
	m, err := gaiji.Load(context.Background(), strings.NewReader("fumiloom-gaiji-v1\ttest\t1\tMIT\nname:字形\tU+845B U+E0100\nname:未登録\tU+845B U+E01EF\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ note, policy, status, value, warning string }{
		{"字形", "", "resolved", "葛\U000e0100", ""},
		{"未登録", "", "resolved", "葛\U000e01ef", "ivs-unregistered"},
		{"単独、U+E0100", "", "resolved", "\U000e0100", "ivs-misplaced"},
		{"灯、U+706F", "preserve", "preserved", "", ""},
		{"未詳", "preserve", "unresolved", "", "gaiji-unresolved"},
	} {
		raw := "※［＃" + tc.note + "］"
		src := "前" + raw
		for _, strict := range []bool{false, true} {
			var out bytes.Buffer
			ds, err := f.Convert(context.Background(), strings.NewReader(src), &out, f.Options{From: "aozora", To: "json", GaijiMap: m, GaijiPolicy: tc.policy, Strict: strict})
			if tc.warning != "" {
				if len(ds) != 1 || ds[0].Code != tc.warning || ds[0].Span != (document.Span{Start: len("前"), End: len(src)}) {
					t.Fatalf("%s: %+v", src, ds)
				}
			} else if len(ds) != 0 {
				t.Fatal(ds)
			}
			if strict && tc.warning != "" {
				if !errors.Is(err, f.ErrStrictWarning) || out.Len() != 0 {
					t.Fatal(err, out.Len())
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			var d document.Document
			if err := json.Unmarshal(out.Bytes(), &d); err != nil {
				t.Fatal(err)
			}
			nodes := d.Blocks[0].Inlines
			if len(nodes) != 2 || nodes[1].Gaiji == nil {
				t.Fatal(nodes)
			}
			g := nodes[1].Gaiji
			if g.Status != tc.status || g.Value != tc.value || g.Raw != raw {
				t.Fatal(g)
			}
		}
	}
}
