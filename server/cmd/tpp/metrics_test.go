package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mark7888/two-place-paste/server/internal/config"
	"github.com/Mark7888/two-place-paste/server/internal/metrics"
)

func TestNewMetricsWhenOff(t *testing.T) {
	t.Parallel()

	m, obs := newMetrics(config.MetricsConfig{}, slog.New(slog.DiscardHandler))
	if m != nil {
		t.Error("newMetrics() built a registry with the listener off")
	}
	// Every observer must be a true nil interface, or the components would
	// call methods on a nil *metrics.Metrics.
	if obs.ws != nil || obs.entries != nil || obs.items != nil || obs.http != nil {
		t.Errorf("observers = %+v, want all nil", obs)
	}
}

func TestMetricsListener(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.DiscardHandler)
	cfg := config.MetricsConfig{Enabled: true, Host: "127.0.0.1", Token: "s3cret"}
	m, obs := newMetrics(cfg, logger)
	if m == nil || obs.ws == nil || obs.entries == nil || obs.items == nil || obs.http == nil {
		t.Fatalf("newMetrics() = %v, %+v; want a registry and every observer", m, obs)
	}
	m.SetState(metrics.State{BlobGroupLimit: 42})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	var wg sync.WaitGroup
	srv := serveMetrics(ln, cfg, m, logger, &wg)
	url := "http://" + ln.Addr().String() + metrics.Path

	get := func(auth string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", url, err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	if code, _ := get(""); code != http.StatusUnauthorized {
		t.Errorf("scrape without the token = %d, want %d", code, http.StatusUnauthorized)
	}
	code, body := get("Bearer s3cret")
	if code != http.StatusOK {
		t.Fatalf("scrape with the token = %d, want %d", code, http.StatusOK)
	}
	for _, want := range []string{`tpp_blob_limit_bytes{scope="group"} 42`, "tpp_build_info", "process_"} {
		if !strings.Contains(body, want) {
			t.Errorf("scrape does not contain %q", want)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	wg.Wait()
}

func TestStartMetricsRefusesATakenPort(t *testing.T) {
	t.Parallel()

	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = taken.Close() })
	port := taken.Addr().(*net.TCPAddr).Port

	logger := slog.New(slog.DiscardHandler)
	cfg := config.MetricsConfig{Enabled: true, Host: "127.0.0.1", Port: port}
	m, _ := newMetrics(cfg, logger)
	var wg sync.WaitGroup
	srv, err := startMetrics(t.Context(), cfg, m, logger, &wg)
	if err == nil {
		_ = srv.Close()
		t.Fatal("startMetrics() error = nil on a taken port")
	}
	if !strings.Contains(err.Error(), "listen for metrics on 127.0.0.1:") {
		t.Errorf("startMetrics() error = %v, want one naming the address", err)
	}
}

func TestIsLoopback(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		host string
		want bool
	}{
		{"127.0.0.1", true},
		{"127.1.2.3", true},
		{"::1", true},
		{"localhost", true},
		{"0.0.0.0", false},
		{"::", false},
		{"192.168.1.10", false},
		{"metrics.internal", false},
	} {
		if got := isLoopback(tt.host); got != tt.want {
			t.Errorf("isLoopback(%q) = %v, want %v", tt.host, got, tt.want)
		}
	}
}
