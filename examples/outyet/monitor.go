package main

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"
)

type monitor struct {
	published atomic.Bool
}

func (m *monitor) poll(ctx context.Context, client *http.Client, probe *http.Request, ticks <-chan time.Time) {
	for ctx.Err() == nil && !m.published.Load() {
		if response, err := client.Do(probe.Clone(ctx)); err == nil {
			_ = response.Body.Close()
			if Observe(m.published.Load(), int32(response.StatusCode)) {
				m.published.Store(true)
				return
			}
		}

		select {
		case <-ctx.Done():
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
		}
	}
}

func (m *monitor) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if m.published.Load() {
			_, _ = fmt.Fprintln(w, "Published.")
			return
		}
		_, _ = fmt.Fprintln(w, "Pending.")
	})
	return mux
}
