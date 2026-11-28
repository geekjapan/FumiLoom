// Package document defines FumiLoom's format-independent document model.
package document

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	SchemaVersion = "0.3"
	MaxBytes      = 8 << 20
	MaxNodes      = 100_000
)

var ErrInvalid = errors.New("invalid document")

type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type Metadata struct {
	Title      string   `json:"title"`
	Authors    []string `json:"authors,omitempty"`
	Identifier string   `json:"identifier,omitempty"`
	Language   string   `json:"language"`
	Modified   string   `json:"modified,omitempty"`
}

type Document struct {
	SchemaVersion string     `json:"schemaVersion"`
	Metadata      Metadata   `json:"metadata"`
	WritingMode   string     `json:"writingMode,omitempty"`
	Resources     []Resource `json:"resources,omitempty"`
	Blocks        []Block    `json:"blocks"`
}

type Block struct {
	Type      string       `json:"type"`
	Layout    *BlockLayout `json:"layout,omitempty"`
	BreakKind string       `json:"breakKind,omitempty"`
	Level     int          `json:"level,omitempty"`
	Inlines   []Inline     `json:"inlines"`
	Span      Span         `json:"span"`
}

type Inline struct {
	Type       string        `json:"type"`
	Text       string        `json:"text"`
	Layout     *InlineLayout `json:"layout,omitempty"`
	Width      int           `json:"width,omitempty"`
	Height     int           `json:"height,omitempty"`
	ResourceID string        `json:"resourceId,omitempty"`
	Reading    string        `json:"reading,omitempty"`
	Span       Span          `json:"span"`
}

type BlockLayout struct {
	WritingMode string `json:"writingMode,omitempty"`
	Indent      int    `json:"indent,omitempty"`
	Raise       int    `json:"raise,omitempty"`
	Align       string `json:"align,omitempty"`
}

type InlineLayout struct {
	WritingMode string `json:"writingMode,omitempty"`
	Combine     bool   `json:"combine,omitempty"`
	Emphasis    string `json:"emphasis,omitempty"`
	Bold        bool   `json:"bold,omitempty"`
}

type Resource struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	MediaType string `json:"mediaType,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Data      []byte `json:"-"`
}

type Diagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Span     Span   `json:"span"`
}

var languageTag = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z]{2})?$`)

// ValidRune reports whether XML 1.0 permits r in document text.
func ValidRune(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' ||
		(r >= 0x20 && r <= 0xd7ff) || (r >= 0xe000 && r <= 0xfffd) ||
		(r >= 0x10000 && r <= utf8.MaxRune)
}

func validText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !ValidRune(r) {
			return false
		}
	}
	return true
}

// Validate checks bibliographic fields shared by input and output formats.
func (m Metadata) Validate() error {
	if strings.TrimSpace(m.Title) == "" || !languageTag.MatchString(m.Language) || len(m.Authors) > MaxNodes {
		return fmt.Errorf("%w: metadata", ErrInvalid)
	}
	remaining := MaxBytes
	for _, s := range []string{m.Title, m.Language, m.Identifier, m.Modified} {
		if len(s) > remaining || !validText(s) {
			return fmt.Errorf("%w: metadata", ErrInvalid)
		}
		remaining -= len(s)
	}
	if m.Identifier != "" && strings.TrimSpace(m.Identifier) == "" {
		return fmt.Errorf("%w: empty identifier", ErrInvalid)
	}
	for _, author := range m.Authors {
		if len(author) > remaining || strings.TrimSpace(author) == "" || !validText(author) {
			return fmt.Errorf("%w: author", ErrInvalid)
		}
		remaining -= len(author)
	}
	if modified := m.Modified; modified != "" {
		const layout = "2006-01-02T15:04:05Z"
		stamp, err := time.Parse(layout, modified)
		if err != nil || stamp.Year() == 0 || stamp.Format(layout) != modified {
			return fmt.Errorf("%w: modified timestamp", ErrInvalid)
		}
	}
	return nil
}

// Validate checks source order, node shapes and the limits shared by all writers.
func (d *Document) Validate() error {
	if d == nil || (d.SchemaVersion != SchemaVersion && d.SchemaVersion != "0.2" && d.SchemaVersion != "0.1") || d.Blocks == nil {
		return fmt.Errorf("%w: document header", ErrInvalid)
	}
	legacy := d.SchemaVersion == "0.1"
	m2 := d.SchemaVersion == SchemaVersion
	if (!m2 && (d.WritingMode != "" || d.Resources != nil)) || !validWritingMode(d.WritingMode) {
		return fmt.Errorf("%w: document layout or resources", ErrInvalid)
	}
	ids, err := validateResources(d.Resources)
	if err != nil {
		return err
	}
	if legacy && (len(d.Metadata.Authors) != 0 || d.Metadata.Identifier != "") {
		return fmt.Errorf("%w: metadata needs schema 0.2", ErrInvalid)
	}
	if err := d.Metadata.Validate(); err != nil {
		return err
	}
	nodes, textBytes, prev := len(d.Blocks), 0, 0
	if nodes > MaxNodes {
		return fmt.Errorf("%w: node limit", ErrInvalid)
	}
	for i, b := range d.Blocks {
		if (legacy && b.Level != 0) || b.Level < 0 || b.Level > 3 || (b.Type != "heading" && b.Level != 0) {
			return fmt.Errorf("%w: heading level", ErrInvalid)
		}
		if !b.validShape(m2) || b.Inlines == nil || b.Span.Start < prev || b.Span.End < b.Span.Start || b.Span.End > MaxBytes {
			return fmt.Errorf("%w: block %d", ErrInvalid, i)
		}
		if len(b.Inlines) > MaxNodes-nodes {
			return fmt.Errorf("%w: node limit", ErrInvalid)
		}
		nodes += len(b.Inlines)
		prev = b.Span.Start
		for j, n := range b.Inlines {
			if n.Span.Start < prev || n.Span.End <= n.Span.Start || n.Span.End > b.Span.End || (n.Text == "" && n.Type != "image") || len(n.Text) > MaxBytes-textBytes {
				return fmt.Errorf("%w: inline %d/%d", ErrInvalid, i, j)
			}
			textBytes += len(n.Text)
			if len(n.Reading) > MaxBytes-textBytes || !validText(n.Text) || !validText(n.Reading) {
				return fmt.Errorf("%w: inline content %d/%d", ErrInvalid, i, j)
			}
			textBytes += len(n.Reading)
			if l := n.Layout; l != nil && (!m2 || !validWritingMode(l.WritingMode) || (l.Emphasis != "" && l.Emphasis != "dot")) {
				return fmt.Errorf("%w: inline layout", ErrInvalid)
			}
			if n.Type != "image" && (n.ResourceID != "" || n.Width != 0 || n.Height != 0) {
				return fmt.Errorf("%w: unexpected image fields", ErrInvalid)
			}
			switch n.Type {
			case "image":
				if !m2 || len(n.ResourceID) != 68 || !ids[n.ResourceID] || n.Reading != "" || ((n.Width != 0 || n.Height != 0) && !validDimensions(n.Width, n.Height)) {
					return fmt.Errorf("%w: invalid image reference", ErrInvalid)
				}
			case "text", "unknown":
				if n.Reading != "" {
					return fmt.Errorf("%w: unexpected reading", ErrInvalid)
				}
			case "break":
				if legacy || n.Text != "\n" || n.Reading != "" {
					return fmt.Errorf("%w: invalid line break", ErrInvalid)
				}
			case "ruby":
				if n.Reading == "" {
					return fmt.Errorf("%w: empty reading", ErrInvalid)
				}
			default:
				return fmt.Errorf("%w: inline type", ErrInvalid)
			}
			prev = n.Span.End
		}
		prev = b.Span.End
	}
	return nil
}

func validWritingMode(mode string) bool {
	return mode == "" || mode == "horizontal" || mode == "vertical"
}

func (b Block) validShape(m2 bool) bool {
	if b.Type == "boundary" {
		return m2 && b.Span.End > b.Span.Start && b.Layout == nil && len(b.Inlines) == 0 &&
			(b.BreakKind == "page" || b.BreakKind == "recto" || b.BreakKind == "column")
	}
	if b.BreakKind != "" {
		return false
	}
	if l := b.Layout; l != nil && (!m2 || !validWritingMode(l.WritingMode) || l.Indent < 0 || l.Indent > 99 ||
		l.Raise < 0 || l.Raise > 99 || (l.Align != "" && l.Align != "end")) {
		return false
	}
	switch b.Type {
	case "paragraph":
		return true
	case "heading":
		return len(b.Inlines) > 0
	case "image":
		return m2 && len(b.Inlines) == 1 && b.Inlines[0].Type == "image"
	default:
		return false
	}
}
