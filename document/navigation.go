package document

import (
	"strconv"
	"strings"
)

// Navigation describes the chapter boundaries and heading hierarchy of a validated document.
type Navigation struct {
	Chapters []Chapter      `json:"chapters"`
	TOC      []TOCEntry     `json:"toc"`
	Anchors  map[int]string `json:"-"`
}

// Chapter covers the half-open range [Start, End) in Document.Blocks.
type Chapter struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type TOCEntry struct {
	Block    int        `json:"block"`
	Level    int        `json:"level"`
	Chapter  int        `json:"chapter"`
	Anchor   string     `json:"anchor"`
	Label    string     `json:"label"`
	Children []TOCEntry `json:"children,omitempty"`
}

// HasVisibleContent reports whether a block contributes text or an image to a chapter.
func (b Block) HasVisibleContent() bool {
	if b.Type == "rule" {
		return true
	}
	for _, child := range b.Children {
		if child.HasVisibleContent() {
			return true
		}
	}
	for _, in := range b.Inlines {
		if in.visible() {
			return true
		}
	}
	return false
}

// PlanNavigation splits at major headings and nests each heading under the nearest
// preceding heading of a lower level. Legacy documents retain a single chapter.
func PlanNavigation(d *Document) Navigation {
	plan := Navigation{Chapters: []Chapter{{End: len(d.Blocks)}}, TOC: []TOCEntry{}, Anchors: map[int]string{}}
	if d.SchemaVersion != "0.3" && d.SchemaVersion != "0.4" && d.SchemaVersion != SchemaVersion {
		return plan
	}
	var parents []*TOCEntry
	hasContent := false
	for index, block := range d.Blocks {
		if block.Type != "heading" {
			hasContent = hasContent || block.HasVisibleContent()
			continue
		}
		level := max(1, block.Level)
		if level == 1 && hasContent {
			plan.Chapters[len(plan.Chapters)-1].End = index
			plan.Chapters = append(plan.Chapters, Chapter{Start: index, End: len(d.Blocks)})
		}
		hasContent = true
		ordinal := strconv.Itoa(len(plan.Anchors) + 1)
		anchor := "heading-" + ordinal
		plan.Anchors[index] = anchor
		var label strings.Builder
		for _, in := range block.Inlines {
			in.writePlainText(&label)
		}
		title := strings.TrimSpace(strings.ReplaceAll(label.String(), "\n", " "))
		if title == "" {
			title = "見出し " + ordinal
		}
		for len(parents) > 0 && parents[len(parents)-1].Level >= level {
			parents = parents[:len(parents)-1]
		}
		siblings := &plan.TOC
		if len(parents) != 0 {
			siblings = &parents[len(parents)-1].Children
		}
		*siblings = append(*siblings, TOCEntry{Block: index, Level: level, Chapter: len(plan.Chapters) - 1, Anchor: anchor, Label: title})
		parents = append(parents, &(*siblings)[len(*siblings)-1])
	}
	return plan
}
