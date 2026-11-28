// Package reader parses bounded UTF-8 manuscripts into the document IR.
package reader

import (
	"context"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/document"
)

// Read retains recoverable syntax problems as literal nodes with warnings.
func Read(ctx context.Context, r io.Reader, format string) (*document.Document, []document.Diagnostic, error) {
	if format != "plaintext" && format != "aozora" {
		return nil, nil, fmt.Errorf("%w: unsupported input format", document.ErrInvalid)
	}
	if r == nil {
		return nil, nil, fmt.Errorf("%w: missing input", document.ErrInvalid)
	}
	var input strings.Builder
	var buf [32 * 1024]byte
	emptyReads := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		n, err := r.Read(buf[:min(len(buf), document.MaxBytes-input.Len()+1)])
		if n > document.MaxBytes-input.Len() {
			return nil, nil, fmt.Errorf("%w: input exceeds %d bytes", document.ErrInvalid, document.MaxBytes)
		}
		input.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		if n == 0 {
			emptyReads++
			if emptyReads >= 100 {
				return nil, nil, io.ErrNoProgress
			}
		} else {
			emptyReads = 0
		}
	}

	source := input.String()
	if !utf8.ValidString(source) {
		return nil, nil, fmt.Errorf("%w: invalid UTF-8", document.ErrInvalid)
	}
	at := 0
	if strings.HasPrefix(source, "\uFEFF") {
		at = len("\uFEFF")
	}
	d := &document.Document{SchemaVersion: document.SchemaVersion, Metadata: document.Metadata{Title: "Untitled", Language: "ja"}, Blocks: []document.Block{}}
	var p parser
	for at < len(source) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		end := len(source)
		if i := strings.IndexAny(source[at:], "\r\n"); i >= 0 {
			end = at + i
		}
		line := source[at:end]
		b := document.Block{Type: "paragraph", Span: document.Span{Start: at, End: end}, Inlines: []document.Inline{}}
		if err := p.count(); err != nil {
			return nil, nil, err
		}
		if format == "aozora" {
			const open, close = "［＃中見出し］", "［＃中見出し終わり］"
			if strings.HasPrefix(line, open) && strings.HasSuffix(line, close) && len(line) > len(open)+len(close) {
				body := line[len(open) : len(line)-len(close)]
				if !strings.Contains(body, "［＃") {
					b.Type = "heading"
					line = body
					at += len(open)
				}
			}
			if err := p.parseLine(ctx, &b, line, at); err != nil {
				return nil, nil, err
			}
		} else if line != "" {
			if err := p.count(); err != nil {
				return nil, nil, err
			}
			b.Inlines = append(b.Inlines, document.Inline{Type: "text", Text: line, Span: b.Span})
		}
		d.Blocks = append(d.Blocks, b)
		at = end
		if at < len(source) {
			if strings.HasPrefix(source[at:], "\r\n") {
				at++
			}
			at++
		}
	}
	if err := d.Validate(); err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return d, p.warnings, nil
}

type parser struct {
	nodes    int
	warnings []document.Diagnostic
}

func (p *parser) count() error {
	if p.nodes >= document.MaxNodes {
		return fmt.Errorf("%w: node limit", document.ErrInvalid)
	}
	p.nodes++
	return nil
}

// marker returns the next active delimiter, ignoring ordinary fullwidth brackets.
func marker(s string) int {
	for i, r := range s {
		switch r {
		case '｜', '《', '》':
			return i
		case '［':
			if strings.HasPrefix(s[i:], "［＃") {
				return i
			}
		}
	}
	return len(s)
}

// reading scans one bracketed reading, consuming malformed nesting literally.
func reading(s string) (end int, value string) {
	depth := 1
	valid := true
	for i, r := range s {
		switch r {
		case '《':
			depth++
			valid = false
		case '｜':
			valid = false
		case '［':
			if strings.HasPrefix(s[i:], "［＃") {
				valid = false
			}
		case '》':
			depth--
			if depth == 0 {
				if valid {
					value = s[:i]
				}
				return i + len("》"), value
			}
		}
	}
	return len(s), ""
}

func (p *parser) parseLine(ctx context.Context, b *document.Block, line string, offset int) error {
	for len(line) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := p.count(); err != nil {
			return err
		}
		n := marker(line)
		node := document.Inline{Type: "text", Text: line[:n]}
		var code, msg string
		if n == 0 {
			node.Type = "unknown"
			switch {
			case strings.HasPrefix(line, "［＃"):
				n = len(line)
				if close := strings.Index(line, "］"); close >= 0 {
					n = close + len("］")
					code, msg = "unknown-annotation", "unsupported annotation"
				} else {
					code, msg = "malformed-annotation", "unclosed annotation"
				}
			case strings.HasPrefix(line, "｜"):
				baseStart := len("｜")
				n = baseStart + marker(line[baseStart:])
				code, msg = "malformed-ruby", "invalid explicit ruby"
				if strings.HasPrefix(line[n:], "《") {
					base := line[baseStart:n]
					readingStart := n + len("《")
					size, value := reading(line[readingStart:])
					n = readingStart + size
					if base != "" && value != "" {
						node.Type, node.Text, node.Reading = "ruby", base, value
						code = ""
					}
				}
			case strings.HasPrefix(line, "《"):
				size, _ := reading(line[len("《"):])
				n = len("《") + size
				code, msg = "unsupported-ruby", "reading without explicit base"
			default:
				n = len("》")
				code, msg = "malformed-ruby", "unexpected ruby terminator"
			}
		}
		node.Span = document.Span{Start: offset, End: offset + n}
		if code != "" {
			node.Text = line[:n]
			p.warnings = append(p.warnings, document.Diagnostic{Code: code, Severity: "warning", Message: msg, Span: node.Span})
		}
		b.Inlines = append(b.Inlines, node)
		line = line[n:]
		offset += n
	}
	return nil
}
