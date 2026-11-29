package localweb

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/geekjapan/FumiLoom/application"
)

func TestHTTPJobAndArtifactExpiry(t *testing.T) {
	const retention = time.Second
	manager, err := application.NewManager(t.Context(), application.Limits{Retention: retention})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	server := httptest.NewUnstartedServer(nil)
	token := NewToken()
	server.Config.Handler = newHandler(server.Listener.Addr().String(), token, "test", manager, nil)
	server.Start()
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second

	call := func(method, path string, body io.Reader, media string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if media != "" {
			req.Header.Set("Content-Type", media)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, data
	}
	submit := multipartRequest(t, "/v1/jobs", token, `{"from":"plaintext","to":"txt"}`, "記録")
	code, data := call("POST", "/v1/jobs", submit.Body, submit.Header.Get("Content-Type"))
	var job application.Job
	if err := json.Unmarshal(data, &job); code != http.StatusAccepted || err != nil || job.ID == "" {
		t.Fatalf("submission = %d %s (%v)", code, data, err)
	}
	jobPath := "/v1/jobs/" + job.ID
	deadline := time.Now().Add(5 * time.Second)
	for job.State == application.Queued || job.State == application.Running {
		if time.Now().After(deadline) {
			t.Fatal("job did not complete")
		}
		code, data = call("GET", jobPath, nil, "")
		if err := json.Unmarshal(data, &job); code != http.StatusOK || err != nil {
			t.Fatalf("job status = %d %s (%v)", code, data, err)
		}
		if job.State != application.Completed {
			time.Sleep(time.Millisecond)
		}
	}
	if job.State != application.Completed || job.Finished == nil || job.Artifact == nil {
		t.Fatalf("job did not publish: %+v", job)
	}
	artifactPath := "/v1/artifacts/" + job.Artifact.ID
	code, data = call("GET", artifactPath, nil, "")
	if code != http.StatusOK || int64(len(data)) != job.Artifact.Size {
		t.Fatalf("artifact before expiry = %d (%d bytes)", code, len(data))
	}

	time.Sleep(time.Until(job.Finished.Add(retention)))
	for _, path := range []string{jobPath, jobPath + "/diagnostics", jobPath + "/artifacts", artifactPath} {
		code, data = call("GET", path, nil, "")
		var body errorResponse
		err := json.Unmarshal(data, &body)
		if code != http.StatusNotFound || err != nil || body.Code != "not-found" {
			t.Errorf("%s after expiry = %d %s (%v)", path, code, data, err)
		}
	}
}

func TestRequestDeadlineResponse(t *testing.T) {
	manager, err := application.NewManager(t.Context(), application.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	token := NewToken()
	handler := newHandler(testHost, token, "test", manager, nil)

	deadline, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	for _, path := range []string{"/v1/validate", "/v1/inspect", "/v1/jobs"} {
		req := multipartRequest(t, path, token, `{"from":"plaintext","to":"txt"}`, "記録")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req.WithContext(deadline))
		var body errorResponse
		if err := json.Unmarshal(w.Body.Bytes(), &body); w.Code != http.StatusGatewayTimeout || err != nil || body.Code != "timeout" {
			t.Errorf("%s with expired context = %d %s (%v)", path, w.Code, w.Body.String(), err)
		}
	}
}

func TestNativeDeadlineResponse(t *testing.T) {
	manager, err := application.NewManager(t.Context(), application.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	server := httptest.NewUnstartedServer(nil)
	token := NewToken()
	handler := newHandler(server.Listener.Addr().String(), token, "test", manager, nil)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Millisecond)
		defer cancel()
		r.Body = &deadlineBody{ctx: ctx, closer: r.Body}
		handler.ServeHTTP(w, r.WithContext(ctx))
	})
	server.Start()
	defer server.Close()

	submit := multipartRequest(t, "/v1/inspect", token, `{"from":"plaintext"}`, "記録")
	req, err := http.NewRequestWithContext(t.Context(), "POST", server.URL+"/v1/inspect", submit.Body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = submit.Header.Clone()
	client := server.Client()
	client.Timeout = 5 * time.Second
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("expected a JSON timeout response: %v", err)
	}
	defer res.Body.Close()
	var body errorResponse
	if err := json.NewDecoder(res.Body).Decode(&body); res.StatusCode != http.StatusGatewayTimeout || err != nil || body.Code != "timeout" {
		t.Fatalf("response = %d %+v (%v)", res.StatusCode, body, err)
	}
}

type deadlineBody struct {
	ctx    context.Context
	closer io.Closer
}

func (b *deadlineBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (b *deadlineBody) Close() error { return b.closer.Close() }
