package studio

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedStudio(t *testing.T) {
	handler := Handler()
	for _, asset := range []struct {
		path, media, content string
	}{
		{"/", "text/html", "id=\"preview\" sandbox=\"\""},
		{"/studio.css", "text/css", "prefers-color-scheme: dark"},
		{"/studio.js", "text/javascript", "const publicationCSS = "},
	} {
		t.Run(asset.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, asset.path, nil))
			if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), asset.media) ||
				!strings.Contains(rec.Body.String(), asset.content) {
				t.Fatalf("unexpected Studio asset response: HTTP %d %s", rec.Code, rec.Header().Get("Content-Type"))
			}
			if policy := rec.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "default-src 'none'") ||
				!strings.Contains(policy, "connect-src 'self'") || !strings.Contains(policy, "frame-ancestors 'none'") {
				t.Fatalf("unexpected Studio policy: %s", policy)
			}
		})
	}
}
