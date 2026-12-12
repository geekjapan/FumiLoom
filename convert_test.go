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
	"github.com/geekjapan/FumiLoom/writer"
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

func TestResolvedGaijiGraphemeBoundaries(t *testing.T) {
	mapText := "fumiloom-gaiji-v1\tself\t1\tMIT\nname:初声\tU+1100\nname:家族\tU+1F469 U+200D\n"
	m, err := gaiji.Load(context.Background(), strings.NewReader(mapText))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ before, note, after string }{
		{"", "※［＃初声、U+1100］", "《よみ》ᅡ"},
		{"｜", "※［＃初声］", "《よみ》ᅡ"},
		{"ᄀ｜", "※［＃中声、U+1161］", "《よみ》"},
		{"［＃太字］", "※［＃初声］", "［＃太字終わり］ᅡ"},
		{"｜", "※［＃家族］", "《家》👧"},
		{"｜", "※［＃葛、U+845B］", "《かずら》※［＃字形、U+E0100］"},
	} {
		src := tc.before + tc.note + tc.after
		for _, strict := range []bool{false, true} {
			for _, to := range []string{"", "html", "epub", "json"} {
				var out bytes.Buffer
				ds, err := f.Convert(context.Background(), strings.NewReader(src), &out, f.Options{From: "aozora", To: to, GaijiMap: m, Strict: strict})
				if strict {
					if !errors.Is(err, f.ErrStrictWarning) || out.Len() != 0 {
						t.Fatal(src, to, err, ds, out.Len())
					}
				} else if err != nil || (to != "" && out.Len() == 0) {
					t.Fatal(src, to, err, ds)
				}
				found := false
				for _, got := range ds {
					if got.Code == "gaiji-grapheme-boundary" && got.Severity == "warning" && got.Span == (document.Span{Start: len(tc.before), End: len(tc.before) + len(tc.note)}) {
						found = true
					}
				}
				if !found || (!strict && (to == "html" || to == "json") && !strings.Contains(out.String(), tc.note)) {
					t.Fatal(src, ds, out.String())
				}
			}
		}
	}
	for _, src := range []string{"※［＃初声］ᅡ", "｜※［＃初声］ᅡ《よみ》", "｜※［＃家族］👧《家》"} {
		var out bytes.Buffer
		ds, err := f.Convert(context.Background(), strings.NewReader(src), &out, f.Options{From: "aozora", To: "html", GaijiMap: m, Strict: true})
		if err != nil || len(ds) != 0 || out.Len() == 0 {
			t.Fatalf("%s: %v %v", src, err, ds)
		}
	}
}

func TestGaijiBoundaryInTransformedIR(t *testing.T) {
	var transformed *document.Document
	change := func(_ context.Context, d *document.Document) ([]document.Diagnostic, error) {
		transformed = d
		d.Blocks[0].Inlines[0].Children[0].Gaiji.Value = "ᄀ"
		return nil, nil
	}
	var out bytes.Buffer
	src := "｜※［＃星、U+2605］《ほし》ᅡ"
	ds, err := f.Convert(context.Background(), strings.NewReader(src), &out, f.Options{From: "aozora", To: "html", Transforms: []f.Transform{change}})
	if !errors.Is(err, document.ErrInvalid) || out.Len() != 0 || len(ds) != 1 || ds[0].Code != "gaiji-grapheme-boundary" || ds[0].Severity != "error" || src[ds[0].Span.Start:ds[0].Span.End] != "※［＃星、U+2605］" {
		t.Fatal(ds, err)
	}
	if err := writer.Write(context.Background(), &out, "html", transformed); !errors.Is(err, document.ErrInvalid) || out.Len() != 0 {
		t.Fatal(err, out.String())
	}

	// A deliberately authored IR literal can itself begin with a joining scalar.
	g := transformed.Blocks[0].Inlines[0].Children[0].Gaiji
	g.Raw = "ᄀ"
	ds, err = transformed.PreserveSplitGaiji()
	if !errors.Is(err, document.ErrInvalid) || len(ds) != 0 || transformed.Blocks[0].Inlines[0].Children[0].Gaiji != g || g.Status != "resolved" {
		t.Fatal(ds, err, g)
	}
}

func TestJSONPreservesConversionDecisions(t *testing.T) {
	ctx := context.Background()
	mapping, err := gaiji.Load(ctx, strings.NewReader("fumiloom-gaiji-v1\ttest\t1\tMIT\nname:灯火\tU+706F\n"))
	if err != nil {
		t.Fatal(err)
	}
	var saved, restored bytes.Buffer
	opts := f.Options{From: "aozora", To: "json", Title: "原稿", WritingMode: "vertical", GaijiMap: mapping}
	if ds, err := f.Convert(ctx, strings.NewReader("※［＃灯火］"), &saved, opts); err != nil || len(ds) != 0 {
		t.Fatal(ds, err)
	}
	if ds, err := f.Convert(ctx, bytes.NewReader(saved.Bytes()), &restored, f.Options{From: "json", To: "json"}); err != nil || len(ds) != 0 || !bytes.Equal(restored.Bytes(), saved.Bytes()) {
		t.Fatal(ds, err, restored.String())
	}
}

func TestLegacyJSONWritingModeOverride(t *testing.T) {
	const src = `{"schemaVersion":"0.1","metadata":{"title":"本","language":"ja"},"blocks":[]}`
	for _, mode := range []string{"", "vertical"} {
		var out bytes.Buffer
		ds, err := f.Convert(context.Background(), strings.NewReader(src), &out, f.Options{From: "json", To: "json", WritingMode: mode})
		var d document.Document
		if err != nil || json.Unmarshal(out.Bytes(), &d) != nil || d.WritingMode != mode || mode == "" && d.SchemaVersion != "0.1" {
			t.Fatal(ds, err, out.String())
		}
	}
}

func TestExplicitMappingReplacesSavedGaijiWarning(t *testing.T) {
	ctx := context.Background()
	var saved, out bytes.Buffer
	opts := f.Options{From: "aozora", To: "json"}
	if ds, err := f.Convert(ctx, strings.NewReader("※［＃灯火］"), &saved, opts); err != nil || len(ds) != 1 || ds[0].Code != "gaiji-unresolved" {
		t.Fatal(ds, err)
	}
	mapping, err := gaiji.Load(ctx, strings.NewReader("fumiloom-gaiji-v1\ttest\t1\tMIT\nname:灯火\tU+706F\n"))
	if err != nil {
		t.Fatal(err)
	}
	opts = f.Options{From: "json", To: "json", GaijiMap: mapping, Strict: true}
	ds, err := f.Convert(ctx, &saved, &out, opts)
	if err != nil || len(ds) != 0 || !strings.Contains(out.String(), `"value":"灯"`) {
		t.Fatal(err, ds, out.String())
	}
}

func TestWebNovelOptIn(t *testing.T) {
	const rule = "［＃区切り線］"
	for _, enabled := range []bool{false, true} {
		var out bytes.Buffer
		ds, err := f.Convert(t.Context(), strings.NewReader(rule), &out, f.Options{
			From: "aozora", To: "json", WebNovel: enabled,
		})
		var d document.Document
		if err != nil || json.Unmarshal(out.Bytes(), &d) != nil || len(d.Blocks) != 1 {
			t.Fatalf("opt-in %v: %v %v %s", enabled, err, ds, out.String())
		}
		if enabled {
			if len(ds) != 0 || d.Blocks[0].Type != "rule" {
				t.Fatal(d, ds)
			}
		} else if len(ds) != 1 || ds[0].Code != "unknown-annotation" || d.Blocks[0].Inlines[0].Text != rule {
			t.Fatal(d, ds)
		}
	}
	for _, from := range []string{"plaintext", "markdown", "json", "cbz"} {
		opts := f.Options{From: from, WebNovel: true}
		if !errors.Is(opts.Validate(), f.ErrInvalidOptions) {
			t.Errorf("accepted web novel option for %s", from)
		}
	}
}
