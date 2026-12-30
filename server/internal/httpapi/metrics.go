package httpapi

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// Metrics is told about every HTTP request the relay serves, for its
// Prometheus metrics (SPEC §4.7). route is the pattern that matched, such as
// "GET /admin/api/groups/{id}" — never the request's own path, which would
// carry ids and grow without bound — or empty when no route matched.
//
// WebSocket upgrades are not reported here: a socket lives for hours, and the
// transport counts its connections itself.
type Metrics interface {
	HTTPRequest(route string, code int, took time.Duration)
}

// instrument reports each request to m once the handler has returned. It sits
// outside the mux, which records the matched pattern on the request it was
// given.
func instrument(m Metrics, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The wall clock: this only measures a duration for the metrics.
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.hijacked || rec.status == http.StatusSwitchingProtocols {
			return
		}
		status := rec.status
		if status == 0 {
			// A handler that wrote nothing answered 200, as net/http does.
			status = http.StatusOK
		}
		m.HTTPRequest(r.Pattern, status, time.Since(start))
	})
}

// statusRecorder notes the status a handler answered with. It hijacks and
// unwraps to the writer beneath, so a WebSocket upgrade and
// http.ResponseController keep working through it.
type statusRecorder struct {
	http.ResponseWriter
	status   int
	hijacked bool
}

func (s *statusRecorder) WriteHeader(code int) {
	// Informational answers (103 Early Hints) may come before the real one.
	if s.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b) //nolint:wrapcheck // a transparent wrapper: the handler sees the writer's own error
}

// Hijack hands the connection to the caller, which is what a WebSocket
// upgrade does.
func (s *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := s.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("httpapi: the response writer cannot be hijacked")
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return nil, nil, fmt.Errorf("hijack the connection: %w", err)
	}
	s.hijacked = true
	return conn, brw, nil
}

// Unwrap is for http.ResponseController.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
