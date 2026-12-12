package reader

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strconv"
	"strings"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/decode"
	"github.com/geekjapan/FumiLoom/internal/grapheme"
)

type jsonBook struct {
	document.Document
	Navigation *document.Navigation `json:"navigation,omitempty"`
}

type jsonField struct {
	index   []int
	bit     uint64
	version int
}

type jsonObject struct {
	fields   map[string]jsonField
	required uint64
}

// Derive wire names and required fields from the same tags the JSON writer uses.
var jsonObjects = func() map[reflect.Type]jsonObject {
	objects := map[reflect.Type]jsonObject{}
	for _, t := range []reflect.Type{
		reflect.TypeFor[jsonBook](), reflect.TypeFor[document.Metadata](), reflect.TypeFor[document.Block](),
		reflect.TypeFor[document.Inline](), reflect.TypeFor[document.Span](), reflect.TypeFor[document.Gaiji](),
		reflect.TypeFor[document.InlineLayout](), reflect.TypeFor[document.BlockLayout](), reflect.TypeFor[document.Resource](),
		reflect.TypeFor[document.Navigation](), reflect.TypeFor[document.Chapter](), reflect.TypeFor[document.TOCEntry](),
	} {
		object := jsonObject{fields: map[string]jsonField{}}
		for _, field := range reflect.VisibleFields(t) {
			name, options, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			bit := uint64(1) << len(object.fields)
			object.fields[name] = jsonField{field.Index, bit, jsonFieldVersion(t, name)}
			if options != "omitempty" || t == reflect.TypeFor[document.Resource]() {
				object.required |= bit
			}
		}
		objects[t] = object
	}
	return objects
}()

func jsonFieldVersion(t reflect.Type, name string) int {
	switch name {
	case "authors", "identifier", "level":
		return 2
	case "navigation", "writingMode", "resources", "layout", "breakKind", "resourceId", "width", "height":
		return 3
	case "children":
		if t == reflect.TypeFor[document.Block]() {
			return 5
		}
		if t == reflect.TypeFor[document.Inline]() {
			return 4
		}
	case "gaiji", "marks":
		return 4
	case "source", "href", "ordered", "role":
		return 5
	case "start":
		if t == reflect.TypeFor[document.Block]() {
			return 5
		}
	}
	return 1
}

type irDecoder struct {
	src                         decode.Source
	dec                         *json.Decoder
	ctx                         context.Context
	nodes, marks, toc           int
	firstField                  [6]document.Span
	versionSpan, navigationSpan document.Span
}

func (p *irDecoder) fail(span document.Span, message string) error {
	return &document.ValidationError{Diagnostic: document.Diagnostic{Code: "invalid-ir-json", Severity: "error", Message: message, Span: span}}
}

func (p *irDecoder) token() (json.Token, document.Span, error) {
	start := int(p.dec.InputOffset())
	for start < len(p.src.Text) && strings.ContainsRune(" \t\r\n,:", rune(p.src.Text[start])) {
		start++
	}
	token, err := p.dec.Token()
	end := int(p.dec.InputOffset())
	span := document.Span{Start: p.src.Offset(start), End: p.src.Offset(end)}
	if s, ok := token.(string); ok && strings.ContainsRune(s, '\uFFFD') {
		if at := unpairedEscape(p.src.Text[start:end]); at >= 0 {
			bad := document.Span{Start: span.Start + at, End: span.Start + at + 6}
			return nil, bad, p.fail(bad, "unpaired UTF-16 surrogate")
		}
	}
	return token, span, err
}

// The JSON grammar was checked first, so every Unicode escape has four hex digits.
func unpairedEscape(raw string) int {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		unit, _ := strconv.ParseUint(raw[i+1:i+5], 16, 16)
		i += 4
		if unit < 0xd800 || unit > 0xdfff {
			continue
		}
		if unit <= 0xdbff && i+6 < len(raw) && raw[i+1:i+3] == `\u` {
			low, _ := strconv.ParseUint(raw[i+3:i+7], 16, 16)
			if low >= 0xdc00 && low <= 0xdfff {
				i += 6
				continue
			}
		}
		return i - 5
	}
	return -1
}

func (p *irDecoder) value(v reflect.Value, depth int, fieldName string) (document.Span, error) {
	if err := p.ctx.Err(); err != nil {
		return document.Span{}, err
	}
	token, span, err := p.token()
	if err != nil {
		return span, err
	}
	if depth > 2*(document.MaxInlineDepth+document.MaxBlockDepth)+8 {
		return span, p.fail(span, "JSON nesting limit")
	}
	// IR 0.5 container blocks may serialize empty inline content as null.
	if token == nil && fieldName == "inlines" {
		return span, nil
	}
	if v.Kind() == reflect.Pointer {
		v.Set(reflect.New(v.Type().Elem()))
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Struct:
		if token != json.Delim('{') {
			break
		}
		object := jsonObjects[v.Type()]
		var seen uint64
		for p.dec.More() {
			key, keySpan, err := p.token()
			if err != nil {
				return keySpan, err
			}
			name := key.(string)
			field, ok := object.fields[name]
			if !ok {
				return keySpan, p.fail(keySpan, "unknown JSON field")
			}
			if seen&field.bit != 0 {
				return keySpan, p.fail(keySpan, "duplicate JSON field")
			}
			seen |= field.bit
			if p.firstField[field.version].End == 0 {
				p.firstField[field.version] = keySpan
			}
			valueSpan, err := p.value(v.FieldByIndex(field.index), depth+1, name)
			if err != nil {
				return valueSpan, err
			}
			if v.Type() == reflect.TypeFor[document.Resource]() && name == "mediaType" && v.FieldByIndex(field.index).String() == "" {
				return valueSpan, p.fail(valueSpan, "missing resource media type")
			}
			switch name {
			case "schemaVersion":
				p.versionSpan = valueSpan
			case "navigation":
				p.navigationSpan = valueSpan
			}
		}
		_, end, err := p.token()
		if err == nil && seen&object.required != object.required {
			err = p.fail(end, "missing required JSON field")
		}
		return span, err
	case reflect.Slice:
		if token != json.Delim('[') {
			break
		}
		v.Set(reflect.MakeSlice(v.Type(), 0, 0))
		for p.dec.More() {
			limit := document.MaxNodes
			switch v.Type().Elem() {
			case reflect.TypeFor[document.Resource]():
				limit = document.MaxResources
			case reflect.TypeFor[document.Block](), reflect.TypeFor[document.Inline]():
				p.nodes++
			case reflect.TypeFor[document.Span]():
				p.marks++
			case reflect.TypeFor[document.TOCEntry]():
				p.toc++
			}
			if v.Len() >= limit || max(p.nodes, p.marks, p.toc) > document.MaxNodes {
				_, at, err := p.token()
				if err != nil {
					return at, err
				}
				return at, p.fail(at, "JSON collection limit")
			}
			v.Set(reflect.Append(v, reflect.Zero(v.Type().Elem())))
			if at, err := p.value(v.Index(v.Len()-1), depth+1, ""); err != nil {
				return at, err
			}
		}
		_, _, err := p.token()
		return span, err
	case reflect.String:
		if s, ok := token.(string); ok {
			for _, r := range s {
				if !document.ValidRune(r) {
					return span, p.fail(span, "invalid document character")
				}
			}
			v.SetString(s)
			return span, nil
		}
	case reflect.Int:
		if n, ok := token.(json.Number); ok {
			i, err := strconv.ParseInt(n.String(), 10, strconv.IntSize)
			if err == nil {
				v.SetInt(i)
				return span, nil
			}
		}
	case reflect.Bool:
		if b, ok := token.(bool); ok {
			v.SetBool(b)
			return span, nil
		}
	}
	return span, p.fail(span, "wrong JSON value type")
}

// ReadJSON reads a bounded IR document. JSON errors refer to the JSON stream,
// while retained annotation diagnostics refer to the embedded manuscript spans.
func ReadJSON(ctx context.Context, r io.Reader) (*document.Document, []document.Diagnostic, error) {
	src, ds, err := decode.Read(ctx, r, "utf-8")
	if err != nil {
		return nil, ds, err
	}
	p := irDecoder{src: src, dec: json.NewDecoder(strings.NewReader(src.Text)), ctx: ctx}
	p.dec.UseNumber()
	var book jsonBook
	var root document.Span
	if data := []byte(src.Text); !json.Valid(data) {
		var raw json.RawMessage
		var syntax *json.SyntaxError
		if e := json.Unmarshal(data, &raw); errors.As(e, &syntax) {
			at := int(syntax.Offset) - 1
			if strings.Contains(e.Error(), "unexpected end of JSON input") {
				at = len(data)
			}
			at = max(0, at)
			err = p.fail(document.Span{Start: src.Offset(at), End: src.Offset(min(len(data), at+1))}, e.Error())
		}
	} else {
		root, err = p.value(reflect.ValueOf(&book).Elem(), 0, "")
	}
	if err == nil {
		switch book.SchemaVersion {
		case "0.1", "0.2", "0.3", "0.4", "0.5":
			for version := int(book.SchemaVersion[2]-'0') + 1; version < len(p.firstField); version++ {
				if span := p.firstField[version]; span.End != 0 {
					err = p.fail(span, "field unavailable in specified IR version")
					break
				}
			}
		default:
			err = p.fail(p.versionSpan, "unsupported IR version")
		}
	}
	if err == nil {
		if invalid := book.ValidateContext(ctx); invalid != nil {
			if ctx.Err() != nil {
				return nil, ds, ctx.Err()
			}
			err = p.fail(root, invalid.Error())
		}
	}
	if err == nil && book.Navigation != nil {
		expected := document.PlanNavigation(&book.Document)
		expected.Anchors = nil
		if !reflect.DeepEqual(*book.Navigation, expected) {
			err = p.fail(p.navigationSpan, "navigation disagrees with document headings")
		}
	}
	if err != nil {
		var e *document.ValidationError
		if errors.As(err, &e) {
			ds = append(ds, e.Diagnostic)
		}
		return nil, ds, err
	}
	for i, top := range book.Blocks {
		source := cmp.Or(top.Source, book.Source)
		// Validated descendants inherit the enclosing source.
		for block := range document.WalkBlocks(book.Blocks[i : i+1]) {
			if err := ctx.Err(); err != nil {
				return nil, ds, err
			}
			ds = jsonWarnings(ds, block.Inlines, source)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, ds, err
	}
	return &book.Document, ds, nil
}

func jsonWarnings(ds []document.Diagnostic, nodes []document.Inline, source string) []document.Diagnostic {
	for _, n := range nodes {
		if n.Type == "unknown" {
			ds = append(ds, document.Diagnostic{Code: "unknown-annotation", Severity: "warning", Source: source, Message: "IR contains an unknown annotation", Span: n.Span})
		}
		if g := n.Gaiji; g != nil {
			switch g.Status {
			case "unresolved", "ambiguous", "invalid":
				ds = append(ds, document.Diagnostic{Code: "gaiji-" + g.Status, Severity: "warning", Source: source, Message: "external character is " + g.Status, Span: n.Span})
			case "resolved":
				for v := range grapheme.Variations(g.Value) {
					if v.Status != grapheme.Registered {
						ds = append(ds, document.Diagnostic{Code: "ivs-" + v.Status, Severity: "warning", Source: source, Message: "external character variation selector is " + v.Status, Span: n.Span})
					}
				}
			}
		}
		ds = jsonWarnings(ds, n.Children, source)
	}
	return ds
}
