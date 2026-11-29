package format_test

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/format"
)

func TestRegistrySnapshots(t *testing.T) {
	for _, tc := range []struct {
		list   func() []format.Profile
		lookup func(string) (format.Profile, bool)
		ids    string
	}{
		{format.Readers, format.LookupReader, "aozora plaintext markdown html xhtml json zip cbz"},
		{format.Writers, format.LookupWriter, "epub html json markdown txt"},
	} {
		profiles := tc.list()
		ids := strings.Fields(tc.ids)
		if len(profiles) != len(ids) {
			t.Fatalf("got %d profiles, want %d", len(profiles), len(ids))
		}
		for i, p := range profiles {
			if p.ID != ids[i] {
				t.Fatalf("got %q, want %q", p.ID, ids[i])
			}
			got, ok := tc.lookup(p.ID)
			if !ok || !reflect.DeepEqual(got, p) {
				t.Fatalf("lookup %q differs from inventory", p.ID)
			}
			for _, s := range p.Features {
				if !slices.Contains([]format.Support{format.Full, format.Conditional, format.Fallback, format.Loss, format.Unsupported}, s) {
					t.Fatalf("unknown capability %q for %q", s, p.ID)
				}
			}
			before, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			delete(p.Features, "paragraph")
			if len(p.Encodings) > 0 {
				p.Encodings[0] = "changed"
			}
			if len(p.Resources) > 0 {
				p.Resources[0] = "changed"
			}
			fresh, _ := tc.lookup(p.ID)
			after, err := json.Marshal(fresh)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) || !reflect.DeepEqual(got, fresh) {
				t.Fatalf("inventory mutation changed %q", p.ID)
			}
		}
		for _, id := range []string{"", "HTML", "missing"} {
			if _, ok := tc.lookup(id); ok {
				t.Fatalf("unexpected profile for %q", id)
			}
		}
	}
}

func TestRubyCapabilityAgainstConversion(t *testing.T) {
	source := "先｜山《やま》後"
	span := document.Span{Start: len("先"), End: len("先｜山《やま》")}
	for _, tc := range []struct {
		id      string
		support format.Support
		body    string
	}{
		{"html", format.Full, "<ruby>山<rt>やま</rt></ruby>"},
		{"json", format.Full, `"reading":"やま"`},
		{"markdown", format.Fallback, "山（やま）"},
		{"txt", format.Fallback, "山（やま）"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			profile, ok := format.LookupWriter(tc.id)
			if !ok || profile.Features["ruby"] != tc.support {
				t.Fatalf("registry says %v", profile.Features["ruby"])
			}
			for _, strict := range []bool{false, true} {
				var b bytes.Buffer
				ds, err := fumiloom.Convert(context.Background(), strings.NewReader(source), &b, fumiloom.Options{From: "aozora", To: tc.id, Strict: strict})
				if tc.support == format.Fallback {
					if len(ds) != 1 || ds[0].Code != "FL-W-OUTPUT-RUBY" || ds[0].Span != span {
						t.Fatalf("diagnostics %v, want warning at %v", ds, span)
					}
					if strict {
						if err == nil || b.Len() != 0 {
							t.Fatalf("strict published %d bytes, error %v", b.Len(), err)
						}
						continue
					}
				} else if len(ds) != 0 {
					t.Fatalf("unexpected diagnostics %v", ds)
				}
				if err != nil || !strings.Contains(b.String(), tc.body) {
					t.Fatalf("missing %q, error %v, got %s", tc.body, err, b.String())
				}
			}
		})
	}
}

func TestConditionalMarkupBreaksAndMarkdownFormatting(t *testing.T) {
	md, _ := format.LookupWriter("markdown")
	for _, feature := range []string{"strong", "emphasis", "link", "layout"} {
		if md.Features[feature] != format.Conditional {
			t.Errorf("Markdown %s capability = %s", feature, md.Features[feature])
		}
	}
	for _, id := range []string{"html", "xhtml"} {
		input, _ := format.LookupReader(id)
		if input.Features["soft-break"] != format.Conditional {
			t.Errorf("%s soft-break capability = %s", id, input.Features["soft-break"])
		}
		source := "<html xmlns=\"http://www.w3.org/1999/xhtml\"><body><p>海\n風</p><p><em>甲<br/>乙</em></p></body></html>"
		var buf bytes.Buffer
		ds, err := fumiloom.Convert(context.Background(), strings.NewReader(source), &buf, fumiloom.Options{From: id, To: "markdown"})
		start := strings.Index(source, "<em>")
		end := strings.Index(source, "</em>") + len("</em>")
		if err != nil || len(ds) != 1 || ds[0].Code != "FL-W-OUTPUT-INLINE-FORMAT" || ds[0].Span != (document.Span{Start: start, End: end}) {
			t.Fatalf("%s diagnostics = %v, error = %v", id, ds, err)
		}
		if got := buf.String(); got != "海\n風\n\n甲\\\n乙\n" {
			t.Fatalf("%s to Markdown = %q", id, got)
		}
	}
}
