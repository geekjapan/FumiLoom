// Package contextio checks progress and cancellation at borrowed stream boundaries.
package contextio

import (
	"context"
	"errors"
	"io"
)

type reader struct {
	context.Context
	io.Reader
}

func Reader(ctx context.Context, src io.Reader) io.Reader { return reader{ctx, src} }

func (r reader) Read(p []byte) (int, error) {
	for range 100 {
		if err := r.Err(); err != nil {
			return 0, err
		}
		n, err := r.Reader.Read(p)
		if n < 0 || n > len(p) {
			return 0, errors.New("invalid input reader byte count")
		}
		if canceled := r.Err(); canceled != nil {
			return n, canceled
		}
		if n != 0 || err != nil || len(p) == 0 {
			return n, err
		}
	}
	return 0, io.ErrNoProgress
}

// ErrorCode classifies operational cancellation independently of manuscript validation.
func ErrorCode(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "conversion-canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "conversion-timeout"
	default:
		return ""
	}
}
