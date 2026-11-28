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
	SchemaVersion = "0.2"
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
	SchemaVersion string   `json:"schemaVersion"`
	Metadata      Metadata `json:"metadata"`
	Blocks        []Block  `json:"blocks"`
}

type Block struct {
	Type    string   `json:"type"`
	Level   int      `json:"level,omitempty"`
	Inlines []Inline `json:"inlines"`
	Span    Span     `json:"span"`
}

type Inline struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Reading string `json:"reading,omitempty"`
	Span    Span   `json:"span"`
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
	if d == nil || (d.SchemaVersion != SchemaVersion && d.SchemaVersion != "0.1") || d.Blocks == nil {
		return fmt.Errorf("%w: document header", ErrInvalid)
	}
	legacy := d.SchemaVersion == "0.1"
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
		if (b.Type != "paragraph" && b.Type != "heading") || b.Inlines == nil || (b.Type == "heading" && len(b.Inlines) == 0) || b.Span.Start < prev || b.Span.End < b.Span.Start || b.Span.End > MaxBytes {
			return fmt.Errorf("%w: block %d", ErrInvalid, i)
		}
		if len(b.Inlines) > MaxNodes-nodes {
			return fmt.Errorf("%w: node limit", ErrInvalid)
		}
		nodes += len(b.Inlines)
		prev = b.Span.Start
		for j, n := range b.Inlines {
			if n.Span.Start < prev || n.Span.End <= n.Span.Start || n.Span.End > b.Span.End || n.Text == "" || len(n.Text) > MaxBytes-textBytes {
				return fmt.Errorf("%w: inline %d/%d", ErrInvalid, i, j)
			}
			textBytes += len(n.Text)
			if len(n.Reading) > MaxBytes-textBytes || !validText(n.Text) || !validText(n.Reading) {
				return fmt.Errorf("%w: inline content %d/%d", ErrInvalid, i, j)
			}
			textBytes += len(n.Reading)
			switch n.Type {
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
