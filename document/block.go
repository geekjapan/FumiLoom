package document

import (
	"fmt"
	"iter"
)

// WalkBlocks visits the blocks of a validated document in reading order.
func WalkBlocks(blocks []Block) iter.Seq[*Block] {
	return func(yield func(*Block) bool) {
		var walk func([]Block) bool
		walk = func(bs []Block) bool {
			for i := range bs {
				if !yield(&bs[i]) || !walk(bs[i].Children) {
					return false
				}
			}
			return true
		}
		walk(blocks)
	}
}

func (v *inlineValidation) blocks(bs []Block, parent Span, source, parentType string, depth int, recoverNodes *[]locatedInline) error {
	if depth > MaxBlockDepth || len(bs) > v.nodes {
		return fmt.Errorf("%w: block depth or node limit", ErrInvalid)
	}
	v.nodes -= len(bs)
	maxLevel := 3
	if v.m4 {
		maxLevel = 6
	}
	prev := parent.Start
	var entries map[string]int
	cover := false
	for i, b := range bs {
		if err := v.ctx.Err(); err != nil {
			return err
		}
		if (v.legacy && b.Level != 0) || b.Level < 0 || b.Level > maxLevel || (b.Type != "heading" && b.Level != 0) {
			return fmt.Errorf("%w: heading level", ErrInvalid)
		}
		if b.Role != "" {
			if !v.m4 || depth != 1 {
				return fmt.Errorf("%w: role requires a top-level 0.5 block", ErrInvalid)
			}
			switch b.Role {
			case "cover":
				if cover || b.Type != "image" {
					return fmt.Errorf("%w: expected a single cover image", ErrInvalid)
				}
				cover = true
			case "preface", "afterword", "running-head":
				if b.Type != "paragraph" {
					return fmt.Errorf("%w: expected a paragraph for %s", ErrInvalid, b.Role)
				}
			default:
				return fmt.Errorf("%w: unknown block role", ErrInvalid)
			}
		}
		entry := source
		if b.Source != "" {
			if !v.m4 || ValidateResourcePath(b.Source) != nil || !v.text(b.Source) || (depth > 1 && b.Source != source) {
				return fmt.Errorf("%w: block source", ErrInvalid)
			}
			entry = b.Source
		}
		start := prev
		if depth == 1 && entry != source {
			if entries == nil {
				entries = make(map[string]int)
			}
			start = entries[entry]
			entries[entry] = b.Span.End
		} else {
			prev = b.Span.End
		}
		if !b.validShape(v.m2, v.m4) || (parentType == "list") != (b.Type == "item") ||
			b.Span.Start < start || b.Span.End < b.Span.Start || b.Span.End > parent.End {
			return fmt.Errorf("%w: block %d", ErrInvalid, i)
		}
		v.checkGaiji = false
		if err := v.check(b.Inlines, b.Span, 1, false); err != nil {
			return fmt.Errorf("block %d: %w", i, err)
		}
		if v.checkGaiji {
			if err := gaijiBoundaries(b.Inlines, entry, recoverNodes); err != nil {
				return err
			}
		}
		if len(b.Children) > 0 {
			if err := v.blocks(b.Children, b.Span, entry, b.Type, depth+1, recoverNodes); err != nil {
				return err
			}
		}
	}
	return nil
}
