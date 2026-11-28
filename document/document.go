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
	SchemaVersion = "0.1"
	MaxBytes      = 8 << 20
	MaxNodes      = 100_000
)

var ErrInvalid = errors.New("invalid document")

type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type Metadata struct {
	Title    string `json:"title"`
	Language string `json:"language"`
	Modified string `json:"modified,omitempty"`
}

type Document struct {
	SchemaVersion string   `json:"schemaVersion"`
	Metadata      Metadata `json:"metadata"`
	Blocks        []Block  `json:"blocks"`
}

type Block struct {
	Type    string   `json:"type"`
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

func validText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0xfffe || r == 0xffff {
			return false
		}
	}
	return true
}

// Validate checks source order, node shapes and the limits shared by all writers.
func (d *Document) Validate() error {
	if d == nil || d.SchemaVersion != SchemaVersion || d.Blocks == nil {
		return fmt.Errorf("%w: document header", ErrInvalid)
	}
	if len(d.Metadata.Title) > MaxBytes || len(d.Metadata.Language) > MaxBytes-len(d.Metadata.Title) || strings.TrimSpace(d.Metadata.Title) == "" || !validText(d.Metadata.Title) || !languageTag.MatchString(d.Metadata.Language) {
		return fmt.Errorf("%w: metadata", ErrInvalid)
	}
	if modified := d.Metadata.Modified; modified != "" {
		const layout = "2006-01-02T15:04:05Z"
		if len(modified) != len(layout) || len(modified) > MaxBytes-len(d.Metadata.Title)-len(d.Metadata.Language) {
			return fmt.Errorf("%w: modified timestamp", ErrInvalid)
		}
		stamp, err := time.Parse(layout, modified)
		if err != nil || stamp.Year() == 0 || stamp.Format(layout) != modified {
			return fmt.Errorf("%w: modified timestamp", ErrInvalid)
		}
	}
	nodes, textBytes, prev := len(d.Blocks), 0, 0
	if nodes > MaxNodes {
		return fmt.Errorf("%w: node limit", ErrInvalid)
	}
	for i, b := range d.Blocks {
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
