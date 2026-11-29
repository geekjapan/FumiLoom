package localweb

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/geekjapan/FumiLoom/application"
	"github.com/geekjapan/FumiLoom/document"
)

const (
	maxManuscript = application.MaxArchiveBytes
	maxGaijiMap   = application.MaxGaijiMapBytes
	maxOptions    = 16 << 10
	maxBody       = maxManuscript + document.MaxTotalResourceBytes + maxGaijiMap + (256 << 10)
)

var errUpload = errors.New("invalid multipart upload")

func readUpload(w http.ResponseWriter, r *http.Request) (application.Request, func(), error) {
	req := application.Request{Assets: make(map[string]application.Part)}
	if r.ContentLength > maxBody {
		return req, nil, application.ErrLimit
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	form, err := r.MultipartReader()
	if err != nil {
		return req, nil, errUpload
	}
	file, err := os.CreateTemp("", "fumiloom-upload-*")
	if err != nil {
		return req, nil, err
	}
	cleanup := func() {
		file.Close()
		os.Remove(file.Name())
	}
	ok := false
	defer func() {
		if !ok {
			cleanup()
		}
	}()

	options := false
	var position, assetBytes int64
	for {
		if err = r.Context().Err(); err != nil {
			return req, nil, err
		}
		part, err := form.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return req, nil, uploadError(r, err)
		}
		if part.Header.Get("Content-Transfer-Encoding") != "" {
			return req, nil, errUpload
		}
		name := part.FormName()
		if name == "options" {
			if options {
				return req, nil, errUpload
			}
			raw, err := io.ReadAll(io.LimitReader(part, maxOptions+1))
			if err != nil {
				return req, nil, uploadError(r, err)
			}
			if len(raw) > maxOptions {
				return req, nil, application.ErrLimit
			}
			if err := decodeOptions(raw, &req.Options); err != nil {
				return req, nil, errUpload
			}
			options = true
			continue
		}

		var limit int64
		logical := strings.TrimPrefix(name, "asset:")
		switch {
		case name == "manuscript" && req.Input.Reader == nil:
			limit = maxManuscript
		case name == "gaiji_map" && req.GaijiMap == nil:
			limit = maxGaijiMap
		case name != logical && document.ValidateResourcePath(logical) == nil:
			if _, exists := req.Assets[logical]; exists {
				return req, nil, errUpload
			}
			if len(req.Assets) >= document.MaxResources {
				return req, nil, application.ErrLimit
			}
			limit = min(document.MaxTotalResourceBytes-assetBytes, document.MaxResourceBytes)
		default:
			return req, nil, errUpload
		}
		n, err := io.Copy(file, io.LimitReader(part, limit+1))
		if err != nil {
			return req, nil, uploadError(r, err)
		}
		if n > limit {
			return req, nil, application.ErrLimit
		}
		value := application.Part{Reader: io.NewSectionReader(file, position, n), Size: n}
		position += n
		switch name {
		case "manuscript":
			req.Input = value
		case "gaiji_map":
			req.GaijiMap = &value
		default:
			req.Assets[logical] = value
			assetBytes += n
		}
	}
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return req, nil, uploadError(r, err)
	}
	if !options || req.Input.Reader == nil {
		return req, nil, errUpload
	}
	ok = true
	return req, cleanup, nil
}

func uploadError(r *http.Request, err error) error {
	if canceled := r.Context().Err(); canceled != nil {
		return canceled
	}
	var larger *http.MaxBytesError
	if errors.As(err, &larger) {
		return application.ErrLimit
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return err
	}
	return errUpload
}

func decodeOptions(raw []byte, dst *application.Settings) error {
	if !utf8.Valid(raw) {
		return errUpload
	}
	fields := json.NewDecoder(bytes.NewReader(raw))
	token, err := fields.Token()
	if err != nil || token != json.Delim('{') {
		return errUpload
	}
	seen := make(map[string]bool)
	for fields.More() {
		token, err = fields.Token()
		name, ok := token.(string)
		if err != nil || !ok || seen[name] {
			return errUpload
		}
		switch name {
		case "from", "to", "encoding", "title", "authors", "language", "identifier", "modified",
			"writing_mode", "strict", "gaiji_policy", "entry", "entry_format":
		default:
			return errUpload
		}
		seen[name] = true
		var value json.RawMessage
		if fields.Decode(&value) != nil || bytes.Equal(value, []byte("null")) {
			return errUpload
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(dst) != nil || decoder.Decode(new(any)) != io.EOF {
		return errUpload
	}
	return nil
}
