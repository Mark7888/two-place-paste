package httpapi_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Mark7888/two-place-paste/server/internal/httpapi"
)

// request is one call HTTPRequest received.
type request struct {
	route string
	code  int
}

type fakeMetrics struct {
	mu   sync.Mutex
	reqs []request
}

func (f *fakeMetrics) HTTPRequest(route string, code int, took time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if took < 0 {
		panic("negative duration")
	}
	f.reqs = append(f.reqs, request{route, code})
}

func (f *fakeMetrics) requests() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request(nil), f.reqs...)
}

func TestMetricsMiddleware(t *testing.T) {
	t.Parallel()

	routes := httpapi.RegistrarFunc(func(mux *http.ServeMux) {
		mux.HandleFunc("GET /groups/{id}", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("GET /silent", func(http.ResponseWriter, *http.Request) {})
		mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("handler bug") })
		mux.HandleFunc("POST /hints", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusCreated)
		})
	})

	tests := []struct {
		name   string
		method string
		path   string
		want   request
	}{
		{"pattern, not path", http.MethodGet, "/groups/g-123", request{"GET /groups/{id}", http.StatusNoContent}},
		{"handler that writes nothing", http.MethodGet, "/silent", request{"GET /silent", http.StatusOK}},
		{"no route", http.MethodGet, "/nowhere", request{"", http.StatusNotFound}},
		{"recovered panic", http.MethodGet, "/boom", request{"GET /boom", http.StatusInternalServerError}},
		{"informational status first", http.MethodPost, "/hints", request{"POST /hints", http.StatusCreated}},
		{"health check", http.MethodGet, "/healthz", request{"GET /healthz", http.StatusOK}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := &fakeMetrics{}
			h := httpapi.NewWithOptions(httpapi.Options{Logger: slog.New(slog.DiscardHandler), Metrics: m}, routes)
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(tt.method, tt.path, nil))
			got := m.requests()
			if len(got) != 1 || got[0] != tt.want {
				t.Errorf("HTTPRequest calls = %+v, want [%+v]", got, tt.want)
			}
		})
	}
}

// A WebSocket upgrade goes through the middleware untouched, and is not
// timed as a request: the socket outlives any histogram bucket.
func TestMetricsMiddlewareLetsWebSocketsThrough(t *testing.T) {
	t.Parallel()

	m := &fakeMetrics{}
	routes := httpapi.RegistrarFunc(func(mux *http.ServeMux) {
		mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			_, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			_ = c.Write(r.Context(), websocket.MessageText, data)
		})
	})
	h := httpapi.NewWithOptions(httpapi.Options{Logger: slog.New(slog.DiscardHandler), Metrics: m}, routes)
	// done closes once the middleware has returned for the socket, which is
	// when it would have reported it.
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		close(done)
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatalf("dial through the middleware: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	if err := c.Write(ctx, websocket.MessageText, []byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, data, err := c.Read(ctx); err != nil || string(data) != "ping" {
		t.Fatalf("read = %q, %v; want the echo", data, err)
	}
	_ = c.Close(websocket.StatusNormalClosure, "")

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("the WebSocket handler did not return")
	}
	if got := m.requests(); len(got) != 0 {
		t.Errorf("the WebSocket upgrade was reported as a request: %+v", got)
	}
}
