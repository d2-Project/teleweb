package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestCFDomainsUpdater_SuccessImmediately(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int32
	attemptCh := make(chan int32, 8)
	mockRefresh := func(ctx context.Context) error {
		n := attempts.Add(1)
		select {
		case attemptCh <- n:
		default:
		}
		return nil
	}

	done := make(chan struct{})
	go func() {
		// 10ms initial delay, 10ms retry delay, 100ms max retry, 30ms steady interval
		runCFDomainsUpdater(ctx, mockRefresh, 10*time.Millisecond, 10*time.Millisecond, 100*time.Millisecond, 30*time.Millisecond)
		close(done)
	}()

	select {
	case n := <-attemptCh:
		if n != 1 {
			t.Fatalf("expected first attempt to be 1, got %d", n)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for initial updater attempt")
	}

	select {
	case n := <-attemptCh:
		if n < 2 {
			t.Fatalf("expected second attempt >= 2, got %d", n)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for steady tick updater attempt")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("updater did not stop upon context cancellation")
	}
}

func TestCFDomainsUpdater_EarlyBootRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int32
	reachedThree := make(chan struct{})
	mockRefresh := func(ctx context.Context) error {
		if attempts.Add(1) < 3 {
			return errors.New("simulated network not ready")
		}
		select {
		case <-reachedThree:
		default:
			close(reachedThree)
		}
		return nil
	}

	done := make(chan struct{})
	go func() {
		// Use tiny intervals for fast, deterministic unit testing
		initialDelay := 5 * time.Millisecond
		initialRetry := 10 * time.Millisecond
		maxRetry := 200 * time.Millisecond
		steadyInterval := 500 * time.Millisecond

		runCFDomainsUpdater(ctx, mockRefresh, initialDelay, initialRetry, maxRetry, steadyInterval)
		close(done)
	}()

	select {
	case <-reachedThree:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("timed out waiting for 3 retry attempts, got %d", attempts.Load())
	}
	cancel()

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("updater did not stop upon context cancellation")
	}

	if count := attempts.Load(); count < 3 {
		t.Fatalf("expected at least 3 attempts to succeed after retries, got %d", count)
	}
}
