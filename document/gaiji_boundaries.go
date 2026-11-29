package document

import (
	"context"
	"strings"

	"github.com/geekjapan/FumiLoom/internal/grapheme"
)

// ValidationError reports a document constraint with its manuscript location.
type ValidationError struct {
	Diagnostic Diagnostic
}

func (e *ValidationError) Error() string { return e.Diagnostic.Message }
func (e *ValidationError) Unwrap() error { return ErrInvalid }

type locatedInline struct {
	node   *Inline
	source string
}

type projectedGaiji struct {
	start, end int
	node       *Inline
}

// Traverse each node once in display order. Ruby readings and kanbun marks
// occupy auxiliary boxes; only their base participates in the main text flow.
func gaijiBoundaries(nodes []Inline, source string, recoverNodes *[]locatedInline) error {
	var text strings.Builder
	var edges []int
	var glyphs []projectedGaiji
	var project func([]Inline)
	project = func(nodes []Inline) {
		for i := range nodes {
			n := &nodes[i]
			marked := n.Layout != nil || n.Type == "ruby" || n.Type == "warichu" || n.Type == "kanbun" || n.Type == "strong" || n.Type == "emphasis" || n.Type == "link" || n.Type == "code"
			if marked {
				edges = append(edges, text.Len())
			}
			switch {
			case n.Type == "image" || n.Type == "break" || (n.Gaiji != nil && n.Gaiji.Status == "image"):
				text.WriteByte('\n') // Forced cluster boundary at a replaced object or line break.
			case n.Gaiji != nil && (n.Gaiji.Status == "resolved" || n.Gaiji.Status == "preserved"):
				start := text.Len()
				if n.Gaiji.Status == "resolved" {
					text.WriteString(n.Gaiji.Value)
				} else {
					text.WriteString(n.Gaiji.Raw)
				}
				glyphs = append(glyphs, projectedGaiji{start, text.Len(), n})
			case n.Gaiji != nil:
				text.WriteString(n.Gaiji.Raw)
			case n.Children != nil:
				project(n.Children)
			default:
				text.WriteString(n.Text)
			}
			if marked {
				edges = append(edges, text.Len())
			}
		}
	}
	project(nodes)
	for start, end := range grapheme.Clusters(text.String()) {
		for len(edges) > 0 && edges[0] <= start {
			edges = edges[1:]
		}
		for len(glyphs) > 0 && glyphs[0].end <= start {
			glyphs = glyphs[1:]
		}
		if len(edges) == 0 || len(glyphs) == 0 {
			break
		}
		if edges[0] >= end {
			continue
		}
		for _, g := range glyphs {
			if g.start >= end {
				break
			}
			if recoverNodes == nil || g.node.Gaiji.Status == "preserved" {
				return &ValidationError{Diagnostic: Diagnostic{Source: source, Code: "gaiji-grapheme-boundary", Severity: "error", Message: "inline annotation splits an extended grapheme containing an external character", Span: g.node.Span}}
			}
			if len(*recoverNodes) == 0 || (*recoverNodes)[len(*recoverNodes)-1].node != g.node {
				*recoverNodes = append(*recoverNodes, locatedInline{g.node, source})
			}
		}
	}
	return nil
}

// PreserveSplitGaiji substitutes original notes for resolved characters where
// an annotation would split their grapheme. It makes a single recovery pass.
func (d *Document) PreserveSplitGaiji() ([]Diagnostic, error) {
	return d.PreserveSplitGaijiContext(context.Background())
}

// PreserveSplitGaijiContext observes cancellation and rolls back incomplete repairs.
func (d *Document) PreserveSplitGaijiContext(ctx context.Context) ([]Diagnostic, error) {
	var nodes []locatedInline
	if err := d.validate(ctx, &nodes); err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, nil
	}
	originals := make([]*Gaiji, len(nodes))
	ds := make([]Diagnostic, 0, len(nodes))
	for i, located := range nodes {
		n := located.node
		originals[i] = n.Gaiji
		literal := *n.Gaiji
		literal.Status, literal.Value = "preserved", ""
		n.Gaiji = &literal
		ds = append(ds, Diagnostic{Source: located.source, Code: "gaiji-grapheme-boundary", Severity: "warning", Message: "external character note preserved because replacement would split an annotated grapheme", Span: n.Span})
	}
	if err := d.ValidateContext(ctx); err != nil {
		for i, n := range nodes {
			n.node.Gaiji = originals[i]
		}
		return nil, err
	}
	return ds, nil
}
