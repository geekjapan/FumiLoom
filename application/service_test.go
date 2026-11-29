package application_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/application"
)

func testRequest(body, output string) application.Request {
	return application.Request{
		Options: application.Settings{From: "aozora", To: output, Title: "港のノート", WritingMode: "vertical"},
		Input:   application.Part{Reader: strings.NewReader(body), Size: int64(len(body))},
	}
}

func TestServiceSharesConversionResults(t *testing.T) {
	const manuscript = "｜海《うみ》の記録。［＃未対応の注記］\n"
	for _, format := range []string{"epub", "html", "json", "markdown", "txt"} {
		t.Run(format, func(t *testing.T) {
			var core, service bytes.Buffer
			want, err := fumiloom.Convert(t.Context(), strings.NewReader(manuscript), &core,
				fumiloom.Options{From: "aozora", To: format, Title: "港のノート", WritingMode: "vertical"})
			if err != nil {
				t.Fatal(err)
			}
			got, err := application.Convert(t.Context(), testRequest(manuscript, format), &service)
			if err != nil || !bytes.Equal(core.Bytes(), service.Bytes()) || !slices.Equal(want, got.Diagnostics) {
				t.Fatalf("Core and application disagree for %s: %v", format, err)
			}
			strict := testRequest(manuscript, format)
			strict.Options.Strict = true
			service.Reset()
			got, err = application.Convert(t.Context(), strict, &service)
			if !errors.Is(err, fumiloom.ErrStrictWarning) || service.Len() != 0 || !slices.Equal(want, got.Diagnostics) {
				t.Fatalf("strict result %v, bytes %d, diagnostic count %d", err, service.Len(), len(got.Diagnostics))
			}
		})
	}
}

func TestServiceEnforcesStreamBoundary(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int64
		err  error
	}{{"trailing", 2, application.ErrLimit}, {"short", 4, io.ErrUnexpectedEOF}} {
		t.Run(tc.name, func(t *testing.T) {
			var dst bytes.Buffer
			r := testRequest("abc", "txt")
			r.Input.Size = tc.size
			_, err := application.Convert(t.Context(), r, &dst)
			if !errors.Is(err, tc.err) || dst.Len() != 0 {
				t.Fatalf("got %v with %d output bytes", err, dst.Len())
			}
		})
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	var dst bytes.Buffer
	_, err := application.Convert(cancelled, testRequest("abc", "txt"), &dst)
	if !errors.Is(err, context.Canceled) || dst.Len() != 0 {
		t.Fatalf("got %v with %d output bytes", err, dst.Len())
	}
}
