// Command outyet monitors a release URL and serves its publication status.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	upstream := flag.String("upstream", "", "release URL to check with HEAD")
	interval := flag.Duration("interval", 30*time.Second, "interval between probes")
	flag.Parse()
	if *interval <= 0 || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	probe, err := newProbe(*upstream)
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, *addr, probe, *interval); err != nil {
		log.Print(err)
		stop()
		os.Exit(1)
	}
}

func newProbe(upstream string) (*http.Request, error) {
	probe, err := http.NewRequest(http.MethodHead, upstream, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid upstream URL: %w", err)
	}
	if (probe.URL.Scheme != "http" && probe.URL.Scheme != "https") || probe.URL.Hostname() == "" {
		return nil, errors.New("-upstream requires an absolute HTTP or HTTPS URL")
	}
	return probe, nil
}

func serve(ctx context.Context, addr string, probe *http.Request, interval time.Duration) error {
	var listen net.ListenConfig
	listener, err := listen.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	log.Printf("listening on http://%s", listener.Addr())

	ctx, cancel := context.WithCancel(ctx)
	state := &monitor{}
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		state.poll(ctx, client, probe, ticker.C)
	}()
	defer func() {
		cancel()
		<-pollDone
	}()

	server := &http.Server{Handler: state.handler(), ReadHeaderTimeout: 5 * time.Second}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(listener) }()
	select {
	case err := <-serveDone:
		return err
	case <-ctx.Done():
		shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		err := server.Shutdown(shutdownCtx)
		if err != nil {
			err = errors.Join(err, server.Close())
		}
		if serveErr := <-serveDone; serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			err = errors.Join(err, serveErr)
		}
		return err
	}
}
