package contextio

import (
	"context"
	"errors"
	"io"
	"testing"
)

type readFunc func([]byte) (int, error)

func (f readFunc) Read(p []byte) (int, error) { return f(p) }

func TestStreamProgressAndCancellation(t *testing.T) {
	for _, n := range []int{-1, 2} {
		r := Reader(t.Context(), readFunc(func([]byte) (int, error) { return n, nil }))
		if _, err := r.Read(make([]byte, 1)); err == nil {
			t.Fatal("accepted invalid count", n)
		}
	}
	calls := 0
	stalled := Reader(t.Context(), readFunc(func([]byte) (int, error) { calls++; return 0, nil }))
	if _, err := io.ReadAll(stalled); !errors.Is(err, io.ErrNoProgress) || calls != 100 {
		t.Fatalf("empty reads=%d err=%v", calls, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	end := Reader(ctx, readFunc(func(p []byte) (int, error) { p[0] = 'x'; cancel(); return 1, io.EOF }))
	if _, err := io.ReadAll(end); !errors.Is(err, context.Canceled) {
		t.Fatalf("final read swallowed cancellation: %v", err)
	}
}
