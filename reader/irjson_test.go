package reader

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/writer"
)

const emptyJSON = `{"schemaVersion":"0.4","metadata":{"title":"雲","language":"ja"},"blocks":[]}`

func TestReadIRJSONTokenLocations(t *testing.T) {
	tests := []struct {
		input, token string
		last         bool
	}{
		{strings.Replace(emptyJSON, `"title"`, `"Title"`, 1), `"Title"`, false},
		{strings.Replace(emptyJSON, `"title"`, `"title":"猫","\u0074itle"`, 1), `"\u0074itle"`, false},
		{strings.Replace(emptyJSON, `"雲"`, `"\ud800"`, 1), `\ud800`, false},
		{strings.Replace(emptyJSON, `"雲"`, `"a\udc00z"`, 1), `\udc00`, false},
		{strings.Replace(emptyJSON, `"雲"`, `"\u0001"`, 1), `"\u0001"`, false},
		{strings.Replace(emptyJSON, `"雲"`, "\xff", 1), "\xff", false},
		{strings.Replace(emptyJSON, `"雲"`, `null`, 1), "null", false},
		{strings.Replace(emptyJSON, `"0.4"`, `"0.6"`, 1), `"0.6"`, false},
		{strings.Replace(emptyJSON, `,"blocks":[]`, `,"blocks":[],"source":""`, 1), `"source"`, false},
		{strings.Replace(emptyJSON, `"blocks":[]`, `"blocks":[{"role":"","type":"paragraph","inlines":[],"span":{"start":0,"end":0}}]`, 1), `"role"`, false},
		{strings.Replace(emptyJSON, `,"blocks":[]`, ``, 1), "}", true},
		{emptyJSON + "  true", "t", true},
		{emptyJSON[:len(emptyJSON)-1], "", true},
	}
	for _, tt := range tests {
		input := "\ufeff" + tt.input
		d, ds, err := ReadJSON(t.Context(), strings.NewReader(input))
		start := strings.Index(input, tt.token)
		if tt.last {
			start = strings.LastIndex(input, tt.token)
		}
		if d != nil || !errors.Is(err, document.ErrInvalid) || len(ds) != 1 || ds[0].Span != (document.Span{Start: start, End: start + len(tt.token)}) {
			t.Errorf("%q: got %#v %v, want error at [%d,%d)", tt.input, ds, err, start, start+len(tt.token))
		}
	}
}

func TestReadIRJSONWireRoundTrip(t *testing.T) {
	for _, version := range []string{"0.1", "0.2", "0.3", "0.4", "0.5"} {
		n := document.Inline{Type: "text", Text: "森", Span: document.Span{Start: 9, End: 11}}
		d := document.Document{SchemaVersion: version, Metadata: document.Metadata{Title: "文書", Language: "ja"}, Blocks: []document.Block{{Type: "heading", Inlines: []document.Inline{n}, Span: n.Span}}}
		if version == "0.4" {
			d.Blocks[0].Inlines[0] = document.Inline{Type: "gaiji", Gaiji: &document.Gaiji{Raw: "※", Status: "resolved", Value: "森", Provenance: "map:local:abcd"}, Span: n.Span}
		}
		if version == "0.5" {
			s := document.Span{Start: 12, End: 13}
			quote := document.Block{Type: "quote", Span: s, Children: []document.Block{{Type: "rule", Span: s}}}
			item := document.Block{Type: "item", Span: s, Children: []document.Block{quote}}
			d.Blocks = append(d.Blocks, document.Block{Type: "list", Span: s, Children: []document.Block{item}})
		}
		var encoded bytes.Buffer
		if err := writer.Write(t.Context(), &encoded, "json", &d); err != nil {
			t.Fatal(err)
		}
		got, ds, err := ReadJSON(t.Context(), &encoded)
		if err != nil || len(ds) != 0 || !reflect.DeepEqual(&d, got) {
			t.Errorf("%s: got %+v, %v, %v", version, got, ds, err)
		}
	}
}

func TestReadIRJSONNavigationResourcesAndWarnings(t *testing.T) {
	nav := strings.Replace(emptyJSON, `"blocks":[]`, `"blocks":[],"navigation":{"chapters":[{"start":0,"end":99}],"toc":[]}`, 1)
	if _, ds, err := ReadJSON(t.Context(), strings.NewReader(nav)); !errors.Is(err, document.ErrInvalid) || len(ds) != 1 {
		t.Fatal(ds, err)
	}
	id := document.ResourceID("absent.png")
	for _, r := range []string{
		`{"id":"` + id + `","path":"absent.png"}`,
		`{"id":"` + id + `","path":"absent.png","mediaType":"","width":0,"height":0,"sha256":""}`,
	} {
		input := strings.Replace(emptyJSON, `"blocks":[]`, `"blocks":[],"resources":[`+r+`]`, 1)
		if _, _, err := ReadJSON(t.Context(), strings.NewReader(input)); !errors.Is(err, document.ErrInvalid) {
			t.Fatal(err)
		}
	}
	input := strings.Replace(emptyJSON, `"blocks":[]`, `"resources":[{"id":"`+id+`","path":"absent.png","mediaType":"image/png","width":2,"height":2,"sha256":"`+strings.Repeat("a", 64)+`"}],"blocks":[{"type":"paragraph","span":{"start":654,"end":657},"inlines":[{"type":"unknown","text":"雲","span":{"start":654,"end":657}}]}]`, 1)
	got, ds, err := ReadJSON(t.Context(), strings.NewReader(input))
	if err != nil || got.Resources[0].Data != nil || len(ds) != 1 || ds[0].Span != (document.Span{Start: 654, End: 657}) {
		t.Fatal(ds, err)
	}
}

func TestReadIRJSONEscapesLimitsAndCancellation(t *testing.T) {
	for raw, want := range map[string]string{`"\uD83D\uDE42"`: "🙂", `"\\uD800"`: `\uD800`, `"\uFFFD"`: "�"} {
		d, _, err := ReadJSON(t.Context(), strings.NewReader(strings.Replace(emptyJSON, `"雲"`, raw, 1)))
		if err != nil || d.Metadata.Title != want {
			t.Fatal(d, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := ReadJSON(ctx, strings.NewReader(emptyJSON)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	tooMany := strings.Replace(emptyJSON, `"ja"`, `"ja","authors":[`+strings.Repeat(`"a",`, document.MaxNodes)+`"z"]`, 1)
	_, ds, err := ReadJSON(t.Context(), strings.NewReader(tooMany))
	if !errors.Is(err, document.ErrInvalid) || len(ds) != 1 || ds[0].Span.Start != strings.Index(tooMany, `"z"`) {
		t.Fatal(ds, err)
	}
}

func FuzzReadIRJSON(f *testing.F) {
	for _, seed := range []string{emptyJSON, "{}", "\xff", strings.Replace(emptyJSON, `雲`, `\ud800`, 1)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		d, _, err := ReadJSON(t.Context(), strings.NewReader(input))
		if err != nil {
			return
		}
		data, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		back, _, err := ReadJSON(t.Context(), bytes.NewReader(data))
		if err != nil || back.Validate() != nil {
			t.Fatal(err)
		}
	})
}

func TestReadIRJSONDiagnosticSources(t *testing.T) {
	unknown := document.Inline{Type: "unknown", Text: "?", Span: document.Span{Start: 97, End: 98}}
	paragraph := document.Block{Type: "paragraph", Span: unknown.Span, Inlines: []document.Inline{unknown}}
	d := document.Document{SchemaVersion: "0.5", Source: "book.md", Metadata: document.Metadata{Title: "海", Language: "ja"},
		Blocks: []document.Block{paragraph, {Type: "quote", Source: "quote.md", Span: unknown.Span, Children: []document.Block{paragraph}}}}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	_, ds, err := ReadJSON(t.Context(), bytes.NewReader(data))
	if err != nil || len(ds) != 2 || ds[0].Source != "book.md" || ds[1].Source != "quote.md" || ds[1].Span != unknown.Span {
		t.Fatal(ds, err)
	}
	bad := strings.Replace(string(data), `"text":"?"`, `"text":false`, 1)
	_, ds, err = ReadJSON(t.Context(), strings.NewReader(bad))
	if err == nil || len(ds) != 1 || ds[0].Source != "" || ds[0].Span.Start != strings.Index(bad, "false") {
		t.Fatal(ds, err)
	}
}
