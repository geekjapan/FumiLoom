package writer

import (
	"errors"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func TestEmbeddedImageBudgetCountsNestedAndRepeatedReferences(t *testing.T) {
	img := document.Resource{ID: "image", Data: make([]byte, 3<<20)}
	p := pageRenderer{ctx: t.Context(), resources: []document.Resource{img}}
	child := document.Inline{Type: "group", Children: []document.Inline{{Type: "gaiji", ResourceID: img.ID}}}
	b := document.Block{Type: "paragraph"}
	for range 16 {
		b.Inlines = append(b.Inlines, child)
	}
	wrapped := []document.Block{{Type: "quote", Children: []document.Block{b}}}
	if size, err := p.embeddedSize(wrapped); err != nil || size != 64<<20 {
		t.Fatalf("64 MiB boundary: %v", err)
	}
	wrapped[0].Children[0].Inlines = append(wrapped[0].Children[0].Inlines, child)
	if _, err := p.embeddedSize(wrapped); !errors.Is(err, document.ErrInvalid) {
		t.Fatalf("over budget: %v", err)
	}
}
