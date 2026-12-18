package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMonitorRetriesUntilPublished(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	results := []struct {
		status int
		err    error
	}{
		{status: http.StatusNotFound},
		{status: http.StatusServiceUnavailable},
		{err: errors.New("upstream unavailable")},
		{status: http.StatusOK},
	}
	requests := make(chan string, len(results))
	var attempt int
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		result := results[attempt]
		attempt++
		requests <- r.Method
		if result.err != nil {
			return nil, result.err
		}
		return &http.Response{StatusCode: result.status, Body: http.NoBody}, nil
	})

	state := &monitor{}
	handler := state.handler()
	assertStatus(t, handler, "Pending.\n")
	ticks := make(chan time.Time)
	done := startPoll(ctx, t, state, transport, ticks)
	for i, result := range results {
		if i != 0 {
			select {
			case ticks <- time.Time{}:
			case <-ctx.Done():
				t.Fatal("poller stopped before retrying")
			}
		}
		if method := receive(ctx, t, requests); method != http.MethodHead {
			t.Fatalf("probe method = %s, want HEAD", method)
		}
		if result.status != http.StatusOK {
			assertStatus(t, handler, "Pending.\n")
		}
	}
	receive(ctx, t, done)
	assertStatus(t, handler, "Published.\n")
}

func TestMonitorCancelsInFlightProbe(t *testing.T) {
	deadline, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(deadline)
	defer cancel()
	started := make(chan struct{})
	canceled := make(chan struct{})
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		close(canceled)
		return nil, r.Context().Err()
	})

	state := &monitor{}
	done := startPoll(ctx, t, state, transport, make(chan time.Time))
	receive(deadline, t, started)
	cancel()
	receive(deadline, t, canceled)
	receive(deadline, t, done)
	assertStatus(t, state.handler(), "Pending.\n")
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func startPoll(ctx context.Context, t *testing.T, state *monitor, transport http.RoundTripper, ticks <-chan time.Time) <-chan struct{} {
	t.Helper()
	probe, err := newProbe("https://example.test/releases/v1")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		state.poll(ctx, &http.Client{Transport: transport}, probe, ticks)
	}()
	return done
}

func receive[T any](ctx context.Context, t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-ctx.Done():
		t.Fatalf("waiting for poller: %v", ctx.Err())
		var zero T
		return zero
	}
}

func assertStatus(t *testing.T, handler http.Handler, want string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := recorder.Body.String(); recorder.Code != http.StatusOK || got != want {
		t.Errorf("GET / = %d %q, want 200 %q", recorder.Code, got, want)
	}
}
