package localweb

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/application"
	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/gaiji"
)

const (
	maxUploads    = 2
	maxInspection = 4 << 20
	syncTimeout   = 60 * time.Second
	defaultPage   = 50
)

var errPage = errors.New("invalid page")
var errMissing = errors.New("missing operation")

type handler struct {
	host    string
	token   string
	version string
	manager *application.Manager
	studio  http.Handler
	uploads chan struct{}
}

func newHandler(host, token, version string, manager *application.Manager, studio http.Handler) http.Handler {
	h := &handler{host, token, version, manager, studio, make(chan struct{}, maxUploads)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/formats", h.formats)
	mux.HandleFunc("GET /v1/version", h.getVersion)
	mux.HandleFunc("POST /v1/validate", h.upload)
	mux.HandleFunc("POST /v1/inspect", h.upload)
	mux.HandleFunc("POST /v1/jobs", h.upload)
	mux.HandleFunc("GET /v1/jobs/{id}", h.job)
	mux.HandleFunc("GET /v1/jobs/{id}/diagnostics", h.job)
	mux.HandleFunc("GET /v1/jobs/{id}/artifacts", h.job)
	mux.HandleFunc("POST /v1/jobs/{id}/cancel", h.job)
	mux.HandleFunc("DELETE /v1/jobs/{id}", h.job)
	mux.HandleFunc("GET /v1/artifacts/{id}", h.artifact)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		if !h.validOrigin(r) {
			w.Header().Set("Connection", "close")
			writeJSON(w, http.StatusForbidden, errorResponse{"origin-denied"})
			return
		}
		path := r.URL.Path
		if h.studio != nil && r.URL.RawQuery == "" && (r.Method == "GET" || r.Method == "HEAD") &&
			(path == "/" || path == "/studio.css" || path == "/studio.js") {
			h.studio.ServeHTTP(w, r)
			return
		}
		auth := r.Header.Values("Authorization")
		if len(auth) != 1 || subtle.ConstantTimeCompare([]byte(auth[0]), []byte("Bearer "+h.token)) != 1 {
			w.Header().Set("Connection", "close")
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, errorResponse{"authentication-required"})
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox; frame-ancestors 'none'")
		// Avoid ServeMux canonical redirects and leave no query transport for credentials.
		if r.URL.RawPath != "" || strings.Contains(path, "//") || strings.Contains(path, "/./") ||
			strings.Contains(path, "/../") || strings.HasSuffix(path, "/.") || strings.HasSuffix(path, "/..") {
			writeError(w, errMissing)
			return
		}
		if r.URL.RawQuery != "" && !strings.HasSuffix(path, "/diagnostics") {
			writeError(w, errPage)
			return
		}
		if _, pattern := mux.Handler(r); pattern == "" {
			writeError(w, errMissing)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (h *handler) validOrigin(r *http.Request) bool {
	if r.Host != h.host {
		return false
	}
	origins := r.Header.Values("Origin")
	return (len(origins) == 0 || (len(origins) == 1 && origins[0] == "http://"+h.host)) &&
		(r.Header.Get("Sec-Fetch-Site") != "cross-site" && r.Header.Get("Sec-Fetch-Site") != "same-site")
}

func (h *handler) formats(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, application.Formats())
}

func (h *handler) getVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Version string `json:"version"`
	}{h.version})
}

type errorResponse struct {
	Code string `json:"error_code"`
}

func errorStatus(err error) (int, string) {
	switch {
	case err == nil:
		return http.StatusOK, ""
	case errors.Is(err, errUpload), errors.Is(err, errPage), errors.Is(err, fumiloom.ErrInvalidOptions), errors.Is(err, application.ErrInvalid):
		return http.StatusBadRequest, "invalid-request"
	case errors.Is(err, application.ErrLimit):
		return http.StatusRequestEntityTooLarge, "limit-exceeded"
	case errors.Is(err, application.ErrBusy):
		return http.StatusTooManyRequests, "busy"
	case errors.Is(err, application.ErrNotFound), errors.Is(err, errMissing):
		return http.StatusNotFound, "not-found"
	case errors.Is(err, application.ErrConflict):
		return http.StatusConflict, "state-conflict"
	case errors.Is(err, application.ErrClosed):
		return http.StatusServiceUnavailable, "closed"
	case errors.Is(err, fumiloom.ErrStrictWarning):
		return http.StatusUnprocessableEntity, "strict-warning"
	case errors.Is(err, document.ErrInvalid), errors.Is(err, gaiji.ErrInvalidMap):
		return http.StatusUnprocessableEntity, "invalid-document"
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "timeout"
	case errors.Is(err, context.Canceled):
		return http.StatusRequestTimeout, "canceled"
	default:
		return http.StatusInternalServerError, "operation-failed"
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	status, code := errorStatus(err)
	if status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "1")
	}
	writeJSON(w, status, errorResponse{code})
}

type diagnosticsPage struct {
	Diagnostics []document.Diagnostic `json:"diagnostics"`
	Total       int                   `json:"total"`
}

type inspectionResponse struct {
	diagnosticsPage
	Code     string          `json:"error_code,omitempty"`
	Document json.RawMessage `json:"document,omitempty"`
}

func (h *handler) upload(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/jobs" {
		ctx, cancel := context.WithTimeout(r.Context(), syncTimeout)
		defer cancel()
		r = r.WithContext(ctx)
	}
	select {
	case h.uploads <- struct{}{}:
		defer func() { <-h.uploads }()
	default:
		writeError(w, application.ErrBusy)
		return
	}
	req, cleanup, err := readUpload(w, r)
	if err != nil {
		writeError(w, err)
		return
	}
	defer cleanup()
	if r.URL.Path == "/v1/jobs" {
		job, err := h.manager.Submit(r.Context(), req)
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Location", "/v1/jobs/"+job.ID)
		writeJSON(w, http.StatusAccepted, job)
		return
	}
	h.inspect(w, r, req)
}

type inspectionBuffer struct{ bytes.Buffer }

func (b *inspectionBuffer) Write(p []byte) (int, error) {
	if len(p) > maxInspection-b.Len() {
		return 0, application.ErrLimit
	}
	return b.Buffer.Write(p)
}

func (h *handler) inspect(w http.ResponseWriter, r *http.Request, req application.Request) {
	var ds []document.Diagnostic
	var b inspectionBuffer
	var err error
	if r.URL.Path == "/v1/inspect" {
		result, runErr := h.manager.Inspect(r.Context(), req, &b)
		ds, err = result.Diagnostics, runErr
	} else {
		result, runErr := h.manager.Validate(r.Context(), req)
		ds, err = result.Diagnostics, runErr
	}
	if timeout := r.Context().Err(); timeout != nil {
		err = timeout
	}
	status, code := errorStatus(err)
	if status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "1")
	}
	out := inspectionResponse{diagnosticsPage: diagnosticsPage{nonNil(ds[:min(len(ds), defaultPage)]), len(ds)}, Code: code}
	if err == nil && b.Len() > 0 {
		out.Document = b.Bytes()
	}
	writeJSON(w, status, out)
}

func nonNil(ds []document.Diagnostic) []document.Diagnostic {
	if ds == nil {
		return []document.Diagnostic{}
	}
	return ds
}

func page(raw string) (offset, limit int, err error) {
	query, err := url.ParseQuery(raw)
	if err != nil {
		return 0, 0, errPage
	}
	values := map[string]int{"offset": 0, "limit": defaultPage}
	for key, v := range query {
		if _, ok := values[key]; !ok || len(v) != 1 {
			return 0, 0, errPage
		}
		n, err := strconv.Atoi(v[0])
		if err != nil || n < 0 {
			return 0, 0, errPage
		}
		values[key] = n
	}
	if values["limit"] < 1 || values["limit"] > 100 {
		return 0, 0, errPage
	}
	return values["offset"], values["limit"], nil
}

func (h *handler) job(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	switch {
	case r.Method == "DELETE":
		if err := h.manager.Delete(id); err != nil {
			writeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(r.Pattern, "/cancel"):
		if err := h.manager.Cancel(id); err != nil {
			writeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(r.Pattern, "/diagnostics"):
		offset, limit, err := page(r.URL.RawQuery)
		if err != nil {
			writeError(w, err)
			return
		}
		ds, total, err := h.manager.Diagnostics(id, offset, limit)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, diagnosticsPage{nonNil(ds), total})
	default:
		job, err := h.manager.Status(id)
		if err != nil {
			writeError(w, err)
			return
		}
		if strings.HasSuffix(r.Pattern, "/artifacts") {
			list := []application.Artifact{}
			if job.Artifact != nil {
				list = append(list, *job.Artifact)
			}
			writeJSON(w, http.StatusOK, map[string][]application.Artifact{"artifacts": list})
			return
		}
		writeJSON(w, http.StatusOK, job)
	}
}

func (h *handler) artifact(w http.ResponseWriter, r *http.Request) {
	a, src, err := h.manager.Artifact(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	defer src.Close()
	digest, err := hex.DecodeString(a.SHA256)
	if err != nil || len(digest) != 32 {
		writeError(w, errors.New("invalid artifact digest"))
		return
	}
	ext, media := artifactType(a.Format)
	control := http.NewResponseController(w)
	_ = control.SetWriteDeadline(time.Now().Add(30 * time.Second))
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Disposition", "attachment; filename=\"document."+ext+"\"")
	w.Header().Set("Content-Length", strconv.FormatInt(a.Size, 10))
	w.Header().Set("Content-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(digest)+":")
	w.WriteHeader(http.StatusOK)
	if r.Method != "HEAD" {
		_, _ = io.CopyN(w, src, a.Size)
	}
}

func artifactType(format string) (extension, media string) {
	switch format {
	case "epub":
		return "epub", "application/epub+zip"
	case "html":
		return "html", "text/html; charset=utf-8"
	case "json":
		return "json", "application/json"
	case "markdown":
		return "md", "text/markdown; charset=utf-8"
	default:
		return "txt", "text/plain; charset=utf-8"
	}
}
