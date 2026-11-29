package mcpstdio

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	"github.com/geekjapan/FumiLoom/application"
	"github.com/geekjapan/FumiLoom/document"
)

type blockSummary struct {
	Type  string        `json:"type"`
	Span  document.Span `json:"span"`
	Level int           `json:"level,omitempty"`
}

type inspection struct {
	SchemaVersion string         `json:"schemaVersion"`
	Blocks        []blockSummary `json:"blocks"`
	Offset        int            `json:"offset"`
	Total         int            `json:"total"`
}

type inspectWriter struct {
	ctx    context.Context
	result *inspection
	limit  int
}

func (w inspectWriter) Write(raw []byte) (int, error) {
	// The core's JSON writer emits a complete document in one write.
	// shortcut: inspect depends on one JSON write, use a streaming decoder if the core streams JSON.
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return 0, errInvalidObject
	}
	for d.More() {
		if err := w.ctx.Err(); err != nil {
			return 0, err
		}
		key, err := d.Token()
		if err != nil {
			return 0, err
		}
		switch key {
		case "schemaVersion":
			if err := d.Decode(&w.result.SchemaVersion); err != nil {
				return 0, err
			}
		case "blocks":
			if t, err := d.Token(); err != nil || t != json.Delim('[') {
				return 0, errInvalidObject
			}
			for d.More() {
				if err := w.ctx.Err(); err != nil {
					return 0, err
				}
				var block blockSummary
				if err := d.Decode(&block); err != nil {
					return 0, err
				}
				if w.result.Total >= w.result.Offset && len(w.result.Blocks) < w.limit {
					w.result.Blocks = append(w.result.Blocks, block)
				}
				w.result.Total++
			}
			if _, err := d.Token(); err != nil {
				return 0, err
			}
		default:
			if err := skipValue(d); err != nil {
				return 0, err
			}
		}
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return 0, errInvalidObject
	}
	if _, err := d.Token(); err != io.EOF {
		return 0, errInvalidObject
	}
	return len(raw), nil
}

func skipValue(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok || (delim != '[' && delim != '{') {
		return nil
	}
	for d.More() {
		if err := skipValue(d); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

func (s service) inspect(ctx context.Context, params callParams) (obj, error) {
	var args struct {
		bookArgs
		pageArgs
	}
	if decodeObject(params.Arguments, &args) != nil {
		return nil, errInvalidObject
	}
	offset, limit, err := args.limits()
	if err != nil {
		return nil, err
	}
	request, closeFiles, err := s.request(ctx, args.bookArgs)
	if err != nil {
		return nil, err
	}
	defer closeFiles()
	value := obj{}
	var result application.Result
	if params.Name == "inspect_document" {
		summary := inspection{Offset: offset, Blocks: make([]blockSummary, 0, limit)}
		result, err = s.manager.Inspect(ctx, request, inspectWriter{ctx: ctx, result: &summary, limit: limit})
		if err == nil {
			value["inspection"] = summary
		}
	} else {
		result, err = s.manager.Validate(ctx, request)
	}
	total := len(result.Diagnostics)
	start, end := min(offset, total), min(offset+limit, total)
	value["diagnostics"] = diagnosticPage(result.Diagnostics[start:end], offset, total)
	return value, err
}
