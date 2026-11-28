package reader

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func TestReadMetadata(t *testing.T) {
	defaults := document.Metadata{Title: "Untitled", Language: "ja"}
	header := "#!fumiloom\r\ntitle: 山の日\rauthor: 一\nauthor: 二\nlanguage: en-US\nidentifier: id:1\nmodified: 2024-02-29T23:59:59Z\n#!end\r\n"
	d := &document.Document{Metadata: defaults}
	start, end, ds, err := readMetadata(context.Background(), "\ufeff"+header+"本文", len("\ufeff"), d)
	want := document.Metadata{Title: "山の日", Authors: []string{"一", "二"}, Language: "en-US", Identifier: "id:1", Modified: "2024-02-29T23:59:59Z"}
	if err != nil || len(ds) != 0 || start != len("\ufeff"+header) || end != start || !reflect.DeepEqual(d.Metadata, want) {
		t.Fatalf("header returned %d, %d, %#v, %v, %#v", start, end, ds, err, d.Metadata)
	}
	for _, source := range []string{"#!fumiloom extra\n", "title: book", "本\n#!fumiloom", ""} {
		d.Metadata = defaults
		start, end, ds, err := readMetadata(context.Background(), source, 0, d)
		if err != nil || len(ds) != 0 || start != 0 || end != 0 || !reflect.DeepEqual(d.Metadata, defaults) {
			t.Errorf("interpreted ordinary text %q", source)
		}
	}
}

func TestMetadataWarningsKeepHeader(t *testing.T) {
	for _, bad := range []string{"title: duplicate", "author:   ", "language: xx--XX", "modified: 2024-02-30T00:00:00Z", "what: ｜山《やま》", "field"} {
		prefix := "#!fumiloom\ntitle: ok\n"
		header := prefix + bad + "\r\n#!end\n"
		d := &document.Document{Metadata: document.Metadata{Title: "Untitled", Language: "ja"}}
		start, end, ds, err := readMetadata(context.Background(), header+"body", 0, d)
		if err != nil || len(ds) != 1 || ds[0].Code != "malformed-metadata" || ds[0].Span != (document.Span{Start: len(prefix), End: len(prefix + bad)}) || d.Metadata.Title != "Untitled" || start != 0 || end != len(header) {
			t.Errorf("field %q returned %d, %d, %#v, %v, %#v", bad, start, end, ds, err, d.Metadata)
		}
	}
	unclosed := "#!fumiloom\ntitle: unfinished"
	d := &document.Document{Metadata: document.Metadata{Title: "Untitled", Language: "ja"}}
	start, end, ds, err := readMetadata(context.Background(), unclosed, 0, d)
	if err != nil || len(ds) != 1 || ds[0].Span != (document.Span{End: len("#!fumiloom")}) || start != 0 || end != len(unclosed) || d.Metadata.Title != "Untitled" {
		t.Fatal(start, end, ds, err)
	}
}

func TestMetadataAuthorLimit(t *testing.T) {
	d := &document.Document{Metadata: document.Metadata{Title: "Untitled", Language: "ja"}}
	source := "#!fumiloom\n" + strings.Repeat("author: A\n", document.MaxNodes+1) + "#!end"
	if _, _, _, err := readMetadata(context.Background(), source, 0, d); !errors.Is(err, document.ErrInvalid) {
		t.Fatalf("author limit: %v", err)
	}
}

func TestMalformedMetadataRemainsLiteral(t *testing.T) {
	header := "#!fumiloom\nextra: 山《やま》\n#!end\n"
	d, ds, err := Read(context.Background(), strings.NewReader("\ufeff"+header+"山《やま》"), "aozora")
	if err != nil || len(ds) != 1 || len(d.Blocks) != 4 {
		t.Fatal(d, ds, err)
	}
	span := document.Span{Start: len("\ufeff#!fumiloom\n"), End: len("\ufeff#!fumiloom\nextra: 山《やま》")}
	if ds[0].Span != span || len(d.Blocks[1].Inlines) != 1 || d.Blocks[1].Inlines[0].Type != "text" || d.Blocks[1].Inlines[0].Text != "extra: 山《やま》" || d.Blocks[3].Inlines[0].Type != "ruby" {
		t.Fatalf("literal fallback or following body changed: %#v, %#v", ds, d.Blocks)
	}
}
