package localweb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/geekjapan/FumiLoom/application"
)

const testHost = "127.0.0.1:4040"

func request(t *testing.T, method, path, token string, body io.Reader) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, "http://"+testHost+path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func TestAccessBoundary(t *testing.T) {
	token := NewToken()
	h := newHandler(testHost, token, "test", nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	server := httptest.NewServer(h)
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second
	cases := []struct {
		name, path, auth, host, origin, fetch string
		code                                  int
	}{
		{"valid API", "/v1/version", token, testHost, "", "", 200},
		{"Studio", "/", "", testHost, "", "none", 204},
		{"anonymous", "/v1/version", "", testHost, "", "", 401},
		{"wrong token", "/v1/version", "different", testHost, "", "", 401},
		{"wrong host", "/v1/version", token, "other.invalid", "", "", 403},
		{"foreign browser origin", "/v1/version", token, testHost, "https://other.invalid", "cross-site", 403},
		{"different local port", "/v1/version", token, testHost, "http://127.0.0.1:4041", "same-site", 403},
		{"opaque origin", "/v1/version", token, testHost, "null", "", 403},
		{"legitimate origin", "/v1/version", token, testHost, "http://" + testHost, "same-origin", 200},
		{"unknown query", "/v1/version?unused=1", token, testHost, "", "", 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), "GET", server.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = tc.host
			if tc.auth != "" {
				req.Header.Set("Authorization", "Bearer "+tc.auth)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.fetch != "" {
				req.Header.Set("Sec-Fetch-Site", tc.fetch)
			}
			response, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != tc.code || response.Header.Get("Access-Control-Allow-Origin") != "" || bytes.Contains(body, []byte(token)) {
				t.Fatalf("unexpected status or response headers: %d", response.StatusCode)
			}
			rejected := tc.code == http.StatusUnauthorized || tc.code == http.StatusForbidden
			if response.Close != rejected {
				t.Errorf("connection close = %v, want %v", response.Close, rejected)
			}
		})
	}
}

func multipartRequest(t *testing.T, path, token, options, manuscript string) *http.Request {
	t.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	if err := form.WriteField("options", options); err != nil {
		t.Fatal(err)
	}
	part, err := form.CreateFormFile("manuscript", "client-name.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, manuscript); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := request(t, "POST", path, token, &b)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return req
}

func TestHTTPConversionAndArtifact(t *testing.T) {
	manager, err := application.NewManager(t.Context(), application.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Error(err)
		}
	})
	token := NewToken()
	h := newHandler(testHost, token, "test", manager, nil)
	call := func(req *http.Request, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: %d, want %d: %s", req.Method, req.URL.Path, w.Code, status, w.Body.String())
		}
		return w
	}
	const source = "海の記録\n"
	const options = `{"from":"plaintext","to":"html","title":"題名","writing_mode":"vertical"}`
	for _, path := range []string{"/v1/validate", "/v1/inspect"} {
		w := call(multipartRequest(t, path, token, options, source), 200)
		var result inspectionResponse
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Total != 0 || (path == "/v1/inspect" && len(result.Document) == 0) {
			t.Fatalf("unexpected inspection: %s, %v", w.Body.String(), err)
		}
	}
	submitted := call(multipartRequest(t, "/v1/jobs", token, options, source), 202)
	var job application.Job
	if err := json.Unmarshal(submitted.Body.Bytes(), &job); err != nil || job.ID == "" || submitted.Header().Get("Location") != "/v1/jobs/"+job.ID {
		t.Fatalf("unexpected job response: %s, %v", submitted.Body.String(), err)
	}
	path := "/v1/jobs/" + job.ID
	deadline := time.Now().Add(5 * time.Second)
	for job.State == application.Queued || job.State == application.Running {
		if time.Now().After(deadline) {
			t.Fatal("job not completed before deadline")
		}
		w := call(request(t, "GET", path, token, nil), 200)
		if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if job.State != application.Completed || job.Artifact == nil {
		t.Fatalf("conversion did not publish an artifact: %+v", job)
	}
	call(request(t, "GET", path+"/diagnostics?offset=0&limit=1", token, nil), 200)
	call(request(t, "GET", path+"/diagnostics?limit=101", token, nil), 400)
	call(request(t, "GET", path+"/artifacts", token, nil), 200)
	artifactPath := "/v1/artifacts/" + job.Artifact.ID
	call(request(t, "GET", artifactPath, "", nil), 401)
	call(request(t, "GET", "/v1/artifacts/nonexistent", token, nil), 404)
	artifact := call(request(t, "GET", artifactPath, token, nil), 200)
	if artifact.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.HasPrefix(artifact.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatal("HTML output was not delivered as an attachment")
	}
	digest := sha256.Sum256(artifact.Body.Bytes())
	if artifact.Header().Get("Content-Digest") != fmt.Sprintf("sha-256=:%s:", base64.StdEncoding.EncodeToString(digest[:])) || fmt.Sprintf("%x", digest) != job.Artifact.SHA256 || int64(artifact.Body.Len()) != job.Artifact.Size {
		t.Fatal("artifact metadata mismatches its bytes")
	}
	var direct bytes.Buffer
	var settings application.Settings
	if err := json.Unmarshal([]byte(options), &settings); err != nil {
		t.Fatal(err)
	}
	if _, err := application.Convert(t.Context(), application.Request{
		Options: settings, Input: application.Part{Reader: strings.NewReader(source), Size: int64(len(source))},
	}, &direct); err != nil || !bytes.Equal(artifact.Body.Bytes(), direct.Bytes()) {
		t.Fatalf("REST and Go artifacts differ: %v", err)
	}
	call(request(t, "DELETE", path, token, nil), 204)
	call(request(t, "GET", artifactPath, token, nil), 404)
}

func TestOpenAPIContract(t *testing.T) {
	data, err := os.ReadFile("../../docs/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	manager, err := application.NewManager(t.Context(), application.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	token := NewToken()
	h := newHandler(testHost, token, "test", manager, nil)
	cases := []struct {
		method, path string
		status       int
	}{
		{"GET", "/v1/formats", 200}, {"GET", "/v1/version", 200},
		{"POST", "/v1/validate", 400}, {"POST", "/v1/inspect", 400}, {"POST", "/v1/jobs", 400},
		{"GET", "/v1/jobs/{id}", 404}, {"GET", "/v1/jobs/{id}/diagnostics", 404},
		{"GET", "/v1/jobs/{id}/artifacts", 404}, {"POST", "/v1/jobs/{id}/cancel", 404},
		{"DELETE", "/v1/jobs/{id}", 404}, {"GET", "/v1/artifacts/{id}", 404},
	}
	var count int
	for _, operations := range spec.Paths {
		count += len(operations)
		if operations["parameters"] != nil {
			count--
		}
	}
	if count != len(cases) {
		t.Fatalf("OpenAPI describes %d operations, want %d", count, len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			var op struct{ Responses map[string]json.RawMessage }
			if err := json.Unmarshal(spec.Paths[tc.path][strings.ToLower(tc.method)], &op); err != nil {
				t.Fatal(err)
			}
			for _, status := range []int{401, tc.status} {
				if len(op.Responses[fmt.Sprint(status)]) == 0 {
					t.Fatalf("OpenAPI is missing response %d", status)
				}
				auth := token
				if status == 401 {
					auth = ""
				}
				req := request(t, tc.method, strings.Replace(tc.path, "{id}", "missing", 1), auth, nil)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != status || !json.Valid(w.Body.Bytes()) {
					t.Fatalf("code %d body %s, want %d and JSON", w.Code, w.Body.String(), status)
				}
			}
		})
	}
}

func TestUploadValidation(t *testing.T) {
	for _, options := range []string{`null`, `{"from":"plaintext","from":"aozora"}`, `{"from":"plaintext","remark":"ignored"}`, `{"from":"plaintext","strict":null}`, `{"From":"plaintext"}`, `{"from":"plaintext","ſtrict":true}`} {
		req := multipartRequest(t, "/v1/jobs", "", options, "原稿")
		if _, cleanup, err := readUpload(httptest.NewRecorder(), req); err == nil {
			cleanup()
			t.Errorf("invalid options accepted: %s", options)
		}
	}
	req := multipartRequest(t, "/v1/jobs", "", `{"from":"plaintext"}`, "原稿")
	req.ContentLength = maxBody + 1
	if _, cleanup, err := readUpload(httptest.NewRecorder(), req); err != application.ErrLimit {
		if cleanup != nil {
			cleanup()
		}
		t.Errorf("oversize upload: %v", err)
	}
}

func TestUploadAdmission(t *testing.T) {
	token := NewToken()
	h := newHandler(testHost, token, "test", nil, nil)
	entered := make(chan struct{}, maxUploads)
	release := make(chan struct{})
	finished := make(chan struct{}, maxUploads)
	t.Cleanup(func() {
		close(release)
		for range maxUploads {
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Error("upload did not release its admission slot")
			}
		}
	})
	for range maxUploads {
		req := request(t, "POST", "/v1/jobs", token, &waitingUpload{entered: entered, release: release})
		req.Header.Set("Content-Type", "multipart/form-data; boundary=book")
		go func() {
			h.ServeHTTP(httptest.NewRecorder(), req)
			finished <- struct{}{}
		}()
	}
	for range maxUploads {
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("accepted upload did not reach the reader")
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, request(t, "POST", "/v1/jobs", token, nil))
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
		t.Fatalf("busy upload: code %d", w.Code)
	}
}

type waitingUpload struct {
	entered chan<- struct{}
	release <-chan struct{}
}

func (r *waitingUpload) Read([]byte) (int, error) {
	r.entered <- struct{}{}
	<-r.release
	return 0, io.EOF
}

func TestValidationDiagnostics(t *testing.T) {
	m, err := application.NewManager(t.Context(), application.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	token := NewToken()
	h := newHandler(testHost, token, "test", m, nil)
	const source = "波［＃未対応の注記］"
	for _, path := range []string{"/v1/validate", "/v1/inspect"} {
		for _, strict := range []bool{false, true} {
			options := fmt.Sprintf(`{"from":"aozora","strict":%t}`, strict)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, multipartRequest(t, path, token, options, source))
			var result inspectionResponse
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if strict && (w.Code != 422 || len(result.Document) != 0 || result.Code != "strict-warning") ||
				!strict && w.Code != 200 {
				t.Fatalf("strict=%v: status=%d, code=%q", strict, w.Code, result.Code)
			}
			if len(result.Diagnostics) != 1 || result.Total != 1 {
				t.Fatalf("wrong diagnostic count: %+v", result)
			}
			d := result.Diagnostics[0]
			if d.Code != "unknown-annotation" || d.Severity != "warning" || d.Span.Start != len("波") || d.Span.End != len(source) {
				t.Fatalf("wrong original-byte diagnosis: %+v", d)
			}
		}
	}
}

func TestLoopbackAndShutdown(t *testing.T) {
	manager, err := application.NewManager(t.Context(), application.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	for _, address := range []string{"0.0.0.0:0", "[::]:0", "localhost:0"} {
		if err := Run(t.Context(), address, NewToken(), "test", manager, nil, nil); err == nil {
			t.Fatalf("accepted disallowed listen address %s", address)
		}
	}
	t.Run("IPv4", func(t *testing.T) {
		checkListener(t, manager, "127.0.0.1")
	})
	t.Run("IPv6", func(t *testing.T) {
		probe, err := net.Listen("tcp6", "[::1]:0")
		if err != nil {
			t.Skipf("IPv6 loopback unavailable: %v", err)
		}
		probe.Close()
		checkListener(t, manager, "::1")
	})
}

func checkListener(t *testing.T, manager *application.Manager, host string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan string, 1)
	done := make(chan error, 1)
	token := NewToken()
	go func() {
		done <- Run(ctx, net.JoinHostPort(host, "0"), token, "test", manager, nil, func(address string) { ready <- address })
	}()
	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not start")
	}
	bound, _, err := net.SplitHostPort(addr)
	if err != nil || bound != host {
		t.Fatalf("wrong listener: %s", addr)
	}
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	req, err := http.NewRequest("GET", "http://"+addr+"/v1/version", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("loopback request: %d", res.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("shutdown timed out")
	}
}

func FuzzUpload(f *testing.F) {
	f.Add([]byte(""), "application/json")
	f.Add([]byte("--sample--\r\n"), "multipart/form-data; boundary=sample")
	f.Fuzz(func(t *testing.T, body []byte, contentType string) {
		if len(body) > 16<<10 || len(contentType) > 1024 {
			return
		}
		req := httptest.NewRequest("POST", "http://"+testHost+"/v1/jobs", bytes.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		if got, cleanup, err := readUpload(httptest.NewRecorder(), req); err == nil {
			defer cleanup()
			n, err := io.Copy(io.Discard, got.Input.Reader)
			if err != nil || n != got.Input.Size {
				t.Fatalf("staging length mismatch: %d, want %d, %v", n, got.Input.Size, err)
			}
		}
	})
}

func FuzzAccessBoundary(f *testing.F) {
	f.Add(testHost, "http://"+testHost, "")
	f.Add("other.invalid", "", "Bearer placeholder")
	f.Fuzz(func(t *testing.T, host, origin, auth string) {
		req := httptest.NewRequest("GET", "http://"+testHost+"/v1/version", nil)
		req.Host = host
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		newHandler(testHost, "placeholder", "test", nil, nil).ServeHTTP(w, req)
		allowed := host == testHost && (origin == "" || origin == "http://"+testHost) && auth == "Bearer placeholder"
		if (w.Code == http.StatusOK) != allowed || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("unexpected authorization response %d", w.Code)
		}
	})
}
