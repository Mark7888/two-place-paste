package metrics

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Path is where the metrics are served on the metrics listener.
const Path = "/metrics"

// Handler returns the metrics listener's handler: GET /metrics and nothing
// else.
//
// A non-empty token is required as "Authorization: Bearer <token>" on every
// request, compared in constant time. An empty one leaves the endpoint open,
// guarded only by the address it listens on.
func (m *Metrics) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	var h http.Handler = http.HandlerFunc(m.serve)
	if token != "" {
		h = requireToken(token, h)
	}
	mux.Handle("GET "+Path, h)
	return mux
}

// serve answers a scrape.
func (m *Metrics) serve(w http.ResponseWriter, r *http.Request) {
	promhttp.HandlerFor(m.gatherer(r.Context()), promhttp.HandlerOpts{
		ErrorLog:      slog.NewLogLogger(m.logger.Handler(), slog.LevelWarn),
		ErrorHandling: promhttp.ContinueOnError,
	}).ServeHTTP(w, r)
}

// gatherer is the long-lived metrics and a fresh read of the state ones.
func (m *Metrics) gatherer(ctx context.Context) prometheus.Gatherer {
	gatherers := prometheus.Gatherers{m.reg}
	if m.state != nil {
		gatherers = append(gatherers, m.snapshot(ctx))
	}
	return gatherers
}

// requireToken refuses a request without the bearer token. The token is
// never logged, and a wrong one is answered the same as a missing one.
func requireToken(token string, next http.Handler) http.Handler {
	want := []byte(token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="tpp metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
