package reader

import (
	"context"
	"fmt"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
)

// readMetadata commits the optional header only after its closing line validates.
func readMetadata(ctx context.Context, source string, at int, d *document.Document) (int, int, []document.Diagnostic, error) {
	const marker = "#!fumiloom"
	if !strings.HasPrefix(source[at:], marker) {
		return at, at, nil, nil
	}
	start := at
	m := d.Metadata
	seen := map[string]bool{}
	var diagnostics []document.Diagnostic
	warning := func(begin, end int, message string) {
		diagnostics = append(diagnostics, document.Diagnostic{Code: "malformed-metadata", Severity: "warning", Message: message, Span: document.Span{Start: begin, End: end}})
	}
	for at < len(source) {
		if err := ctx.Err(); err != nil {
			return start, start, nil, err
		}
		end, next := lineBounds(source, at)
		line := source[at:end]
		if at == start {
			if line != marker {
				return start, start, nil, nil
			}
		} else if line == "#!end" {
			if len(diagnostics) > 0 {
				return start, next, diagnostics, nil
			}
			d.Metadata = m
			return next, next, nil, nil
		} else if len(diagnostics) == 0 {
			key, value, ok := strings.Cut(line, ":")
			value = strings.TrimSpace(value)
			if !ok || value == "" || (seen[key] && key != "author") {
				warning(at, end, "invalid or duplicate metadata field")
				at = next
				continue
			}
			probe := document.Metadata{Title: "Untitled", Language: "ja"}
			switch key {
			case "title":
				probe.Title, m.Title = value, value
			case "language":
				probe.Language, m.Language = value, value
			case "modified":
				probe.Modified, m.Modified = value, value
			case "identifier":
				probe.Identifier, m.Identifier = value, value
			case "author":
				if len(m.Authors) == document.MaxNodes {
					return start, start, nil, fmt.Errorf("%w: author limit", document.ErrInvalid)
				}
				probe.Authors = []string{value}
				m.Authors = append(m.Authors, value)
			default:
				warning(at, end, "unknown metadata field")
			}
			if err := probe.Validate(); err != nil {
				warning(at, end, err.Error())
			}
			seen[key] = true
		}
		at = next
	}
	if len(diagnostics) == 0 {
		warning(start, start+len(marker), "missing metadata header terminator")
	}
	return start, at, diagnostics, nil
}
