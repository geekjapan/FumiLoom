package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestMCPShutdownWaitsForCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() {
			<-ctx.Done()
			time.Sleep(time.Second)
			result <- nil
		}()
		cancel()
		if err := waitMCP(ctx, result); err != nil {
			t.Fatalf("expected completed shutdown, got %v", err)
		}
	})
}

func TestMCPShutdownHasDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		start := time.Now()
		if err := waitMCP(ctx, make(chan error)); !errors.Is(err, errMCPShutdown) {
			t.Fatalf("expected shutdown timeout, got %v", err)
		}
		if elapsed := time.Since(start); elapsed != mcpShutdownGrace {
			t.Fatalf("shutdown waited %v, want %v", elapsed, mcpShutdownGrace)
		}
	})
}
