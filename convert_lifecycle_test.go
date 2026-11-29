package fumiloom_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	f "github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/format"
)

type interruptWrite func([]byte) (int, error)

func (f interruptWrite) Write(p []byte) (int, error) { return f(p) }

func TestCancellationAtFinalWrite(t *testing.T) {
	for _, profile := range format.Writers() {
		ctx, cancel := context.WithCancel(t.Context())
		w := interruptWrite(func(p []byte) (int, error) { cancel(); return len(p), nil })
		ds, err := f.Convert(ctx, strings.NewReader("港"), w, f.Options{From: "plaintext", To: profile.ID})
		if !errors.Is(err, context.Canceled) || len(ds) != 1 || ds[0].Code != "conversion-canceled" {
			t.Fatalf("%s %v %v", profile.ID, ds, err)
		}
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer cancel()
	ds, err := f.Convert(ctx, strings.NewReader("港"), io.Discard, f.Options{From: "plaintext", To: "json"})
	if !errors.Is(err, context.DeadlineExceeded) || len(ds) != 1 || ds[0].Code != "conversion-timeout" {
		t.Fatalf("%v %v", ds, err)
	}
}
