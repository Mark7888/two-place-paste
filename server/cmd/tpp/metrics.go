package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Mark7888/two-place-paste/server/internal/config"
	"github.com/Mark7888/two-place-paste/server/internal/entries"
	"github.com/Mark7888/two-place-paste/server/internal/httpapi"
	"github.com/Mark7888/two-place-paste/server/internal/items"
	"github.com/Mark7888/two-place-paste/server/internal/metrics"
	"github.com/Mark7888/two-place-paste/server/internal/ws"
)

// metricsTimeout bounds reading a scrape request and writing its answer.
// Unlike the relay's listener, which holds WebSockets open for hours, every
// request here is short.
const metricsTimeout = 30 * time.Second

// observers are the metrics each component reports to. They are all nil when
// metrics are off, so the components report nothing; a nil *metrics.Metrics
// is never put in one of these interfaces, where it would not compare equal
// to nil.
type observers struct {
	ws      ws.Metrics
	entries entries.Metrics
	items   items.Metrics
	http    httpapi.Metrics
}

// newMetrics builds the metrics registry when the listener is on, and returns
// nil and empty observers when it is off.
func newMetrics(cfg config.MetricsConfig, logger *slog.Logger) (*metrics.Metrics, observers) {
	if !cfg.Enabled {
		return nil, observers{}
	}
	m := metrics.New(metrics.Options{Version: buildVersion(), Logger: logger})
	return m, observers{ws: m, entries: m, items: m, http: m}
}

// redisPing adapts the Redis client to the metrics' health check.
func redisPing(rdb *redis.Client) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if err := rdb.Ping(ctx).Err(); err != nil {
			return fmt.Errorf("ping redis: %w", err)
		}
		return nil
	}
}

// liveStats adapts the transport's connection counts to the metrics' own.
func liveStats(srv *ws.Server) func() metrics.Live {
	return func() metrics.Live {
		st := srv.Stats()
		return metrics.Live{Sockets: st.Sockets, Devices: st.Devices, Groups: st.Groups}
	}
}

// startMetrics binds the metrics listener and serves it until stopped, under
// wg. Binding happens here, before the relay takes traffic, so a port that is
// taken stops the relay at startup with an error that says so.
func startMetrics(ctx context.Context, cfg config.MetricsConfig, m *metrics.Metrics, logger *slog.Logger, wg *sync.WaitGroup) (*http.Server, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.Addr())
	if err != nil {
		return nil, fmt.Errorf("listen for metrics on %s: %w", cfg.Addr(), err)
	}
	return serveMetrics(ln, cfg, m, logger, wg), nil
}

// serveMetrics serves the metrics on ln until the returned server is shut
// down, under wg.
//
// A listener that fails later is logged and left down: a relay that cannot be
// scraped still relays, and that is the more useful of the two.
func serveMetrics(ln net.Listener, cfg config.MetricsConfig, m *metrics.Metrics, logger *slog.Logger, wg *sync.WaitGroup) *http.Server {
	srv := &http.Server{
		Handler:           m.Handler(cfg.Token),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       metricsTimeout,
		WriteTimeout:      metricsTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	logger.Info("metrics listening",
		slog.String("addr", ln.Addr().String()),
		slog.String("path", metrics.Path),
		slog.Bool("token_required", cfg.Token != ""))
	if cfg.Token == "" && !isLoopback(cfg.Host) {
		logger.Warn("the metrics listener is reachable beyond this host and needs no token; set TPP_METRICS_TOKEN or bind TPP_METRICS_HOST to loopback",
			slog.String("addr", ln.Addr().String()))
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("metrics listener stopped; the relay carries on without it", slog.Any("error", err))
		}
	}()
	return srv
}

// isLoopback reports whether host names only this machine.
func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
