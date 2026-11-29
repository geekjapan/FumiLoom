// Package studio serves the embedded local browser interface.
package studio

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/http"

	"github.com/geekjapan/FumiLoom/internal/bookcss"
)

//go:embed index.html
var page []byte

//go:embed studio.css
var stylesheet []byte

//go:embed studio.js
var interfaceScript []byte

// Handler serves Studio on the same loopback origin as the authenticated API.
func Handler() http.Handler {
	previewCSS, err := json.Marshal(bookcss.Standalone(true))
	if err != nil {
		panic(err)
	}
	script := bytes.Join([][]byte{[]byte("const publicationCSS = "), previewCSS, []byte(";\n"), interfaceScript}, nil)
	mux := http.NewServeMux()
	serve := func(path, mediaType string, data []byte) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", mediaType+"; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(data)
		})
	}
	serve("/{$}", "text/html", page)
	serve("/studio.css", "text/css", stylesheet)
	serve("/studio.js", "text/javascript", script)
	return mux
}
