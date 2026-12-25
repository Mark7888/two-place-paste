package metrics

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
	"github.com/Mark7888/two-place-paste/server/internal/blob"
	"github.com/Mark7888/two-place-paste/server/internal/quota"
	"github.com/Mark7888/two-place-paste/server/internal/store"
)

func newTestMetrics() *Metrics {
	return New(Options{Version: "v1.2.3 (abc)", Logger: slog.New(slog.DiscardHandler)})
}

func TestHandler(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		token      string
		method     string
		path       string
		auth       string
		wantCode   int
		wantBody   string
		wantBearer bool
	}{
		{name: "open endpoint", method: http.MethodGet, path: "/metrics", wantCode: http.StatusOK, wantBody: `tpp_build_info{version="v1.2.3 (abc)"} 1`},
		{name: "open endpoint ignores a token it does not need", method: http.MethodGet, path: "/metrics", auth: "Bearer whatever", wantCode: http.StatusOK},
		{name: "runtime metrics", method: http.MethodGet, path: "/metrics", wantCode: http.StatusOK, wantBody: "go_goroutines"},
		{name: "right token", token: "s3cret", method: http.MethodGet, path: "/metrics", auth: "Bearer s3cret", wantCode: http.StatusOK, wantBody: "tpp_build_info"},
		{name: "missing token", token: "s3cret", method: http.MethodGet, path: "/metrics", wantCode: http.StatusUnauthorized, wantBearer: true},
		{name: "wrong token", token: "s3cret", method: http.MethodGet, path: "/metrics", auth: "Bearer s3cre", wantCode: http.StatusUnauthorized, wantBearer: true},
		{name: "token without the scheme", token: "s3cret", method: http.MethodGet, path: "/metrics", auth: "s3cret", wantCode: http.StatusUnauthorized, wantBearer: true},
		{name: "basic auth is not a bearer token", token: "s3cret", method: http.MethodGet, path: "/metrics", auth: "Basic czNjcmV0", wantCode: http.StatusUnauthorized, wantBearer: true},
		{name: "not GET", method: http.MethodPost, path: "/metrics", wantCode: http.StatusMethodNotAllowed},
		{name: "other path", method: http.MethodGet, path: "/", wantCode: http.StatusNotFound},
		{name: "relay routes are not here", method: http.MethodGet, path: "/healthz", wantCode: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newTestMetrics().Handler(tt.token)
			req := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.auth != "" {
				req.Header.Set("Authorization", tt.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantCode)
			}
			body, _ := io.ReadAll(rec.Body)
			if tt.wantBody != "" && !strings.Contains(string(body), tt.wantBody) {
				t.Errorf("body does not contain %q:\n%s", tt.wantBody, body)
			}
			if got := rec.Header().Get("WWW-Authenticate") != ""; got != tt.wantBearer {
				t.Errorf("WWW-Authenticate set = %v, want %v", got, tt.wantBearer)
			}
			if tt.wantCode == http.StatusUnauthorized && strings.Contains(string(body), tt.token) {
				t.Errorf("a refusal echoed the token: %q", body)
			}
		})
	}
}

// fakeState is a State whose every source answers from fixed values, with a
// switch to make each fallible one fail.
func fakeState(fail map[string]bool, sweep blob.SweepStatus) State {
	errFake := errors.New("fake source down")
	maybe := func(name string) error {
		if fail[name] {
			return errFake
		}
		return nil
	}
	return State{
		Live: func() Live { return Live{Sockets: 5, Devices: 4, Groups: 2} },
		BlobUsage: func(context.Context) (quota.Usage, error) {
			return quota.Usage{Bytes: 1000, Entries: 3}, maybe("blob_usage")
		},
		Evictions: func(context.Context) (quota.Evictions, error) {
			return quota.Evictions{Count: 7, Bytes: 700}, maybe("evictions")
		},
		StoreUsage: func(context.Context) (store.ItemUsage, error) {
			return store.ItemUsage{Bytes: 2000, Items: 9}, maybe("store_usage")
		},
		Uploads:         func() (int, int64) { return 1, 8 << 20 },
		Sweep:           func() blob.SweepStatus { return sweep },
		RedisPing:       func(context.Context) error { return maybe("redis") },
		BlobTotalLimit:  0,
		BlobGroupLimit:  1 << 30,
		StoreTotalLimit: 5 << 30,
		StoreGroupLimit: 100 << 20,
	}
}

func TestStateMetrics(t *testing.T) {
	t.Parallel()

	sweptAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	okSweep := blob.SweepStatus{At: sweptAt, Took: 1500 * time.Millisecond}

	tests := []struct {
		name  string
		fail  map[string]bool
		sweep blob.SweepStatus
		names []string
		want  string
	}{
		{
			name:  "every source answers",
			sweep: okSweep,
			names: []string{
				"tpp_ws_connections", "tpp_ws_devices_online", "tpp_ws_groups_online",
				"tpp_blob_used_bytes", "tpp_blob_entries", "tpp_blob_limit_bytes",
				"tpp_blob_evicted_entries_24h", "tpp_blob_evicted_bytes_24h",
				"tpp_store_used_bytes", "tpp_store_items", "tpp_store_limit_bytes",
				"tpp_uploads_in_progress", "tpp_uploads_reserved_bytes",
				"tpp_sweep_last_run_timestamp_seconds", "tpp_sweep_last_duration_seconds", "tpp_sweep_last_success",
				"tpp_redis_up",
			},
			want: `
# HELP tpp_ws_connections Open WebSocket connections, authenticated or not.
# TYPE tpp_ws_connections gauge
tpp_ws_connections 5
# HELP tpp_ws_devices_online Devices holding an authenticated WebSocket.
# TYPE tpp_ws_devices_online gauge
tpp_ws_devices_online 4
# HELP tpp_ws_groups_online Groups with at least one device online.
# TYPE tpp_ws_groups_online gauge
tpp_ws_groups_online 2
# HELP tpp_blob_used_bytes Ciphertext bytes held in the blob backend for live clipboard entries, including uploads in progress.
# TYPE tpp_blob_used_bytes gauge
tpp_blob_used_bytes 1000
# HELP tpp_blob_entries Clipboard entries held in the blob backend, including uploads in progress.
# TYPE tpp_blob_entries gauge
tpp_blob_entries 3
# HELP tpp_blob_limit_bytes Configured blob storage limit in bytes, by scope: "total" across the relay or the default per "group". 0 is unlimited.
# TYPE tpp_blob_limit_bytes gauge
tpp_blob_limit_bytes{scope="group"} 1.073741824e+09
tpp_blob_limit_bytes{scope="total"} 0
# HELP tpp_blob_evicted_entries_24h Clipboard entries evicted early over the last 24 hours, as the admin dashboard shows them. Use tpp_entries_evicted_total for rates.
# TYPE tpp_blob_evicted_entries_24h gauge
tpp_blob_evicted_entries_24h 7
# HELP tpp_blob_evicted_bytes_24h Ciphertext bytes evicted early over the last 24 hours.
# TYPE tpp_blob_evicted_bytes_24h gauge
tpp_blob_evicted_bytes_24h 700
# HELP tpp_store_used_bytes Bytes held by every group's store together, counting blobs and item records.
# TYPE tpp_store_used_bytes gauge
tpp_store_used_bytes 2000
# HELP tpp_store_items Items held by every group's store together.
# TYPE tpp_store_items gauge
tpp_store_items 9
# HELP tpp_store_limit_bytes Configured store limit in bytes, by scope: "total" across the relay or the default per "group". 0 is unlimited.
# TYPE tpp_store_limit_bytes gauge
tpp_store_limit_bytes{scope="group"} 1.048576e+08
tpp_store_limit_bytes{scope="total"} 5.36870912e+09
# HELP tpp_uploads_in_progress Chunked clipboard entry uploads in progress.
# TYPE tpp_uploads_in_progress gauge
tpp_uploads_in_progress 1
# HELP tpp_uploads_reserved_bytes Blob storage bytes reserved by chunked clipboard entry uploads in progress.
# TYPE tpp_uploads_reserved_bytes gauge
tpp_uploads_reserved_bytes 8.388608e+06
# HELP tpp_sweep_last_run_timestamp_seconds Unix time the most recent blob sweep started.
# TYPE tpp_sweep_last_run_timestamp_seconds gauge
tpp_sweep_last_run_timestamp_seconds 1.7961192e+09
# HELP tpp_sweep_last_duration_seconds How long the most recent blob sweep ran.
# TYPE tpp_sweep_last_duration_seconds gauge
tpp_sweep_last_duration_seconds 1.5
# HELP tpp_sweep_last_success 1 if the most recent blob sweep succeeded, 0 if it failed.
# TYPE tpp_sweep_last_success gauge
tpp_sweep_last_success 1
# HELP tpp_redis_up 1 if Redis answered a PING during this scrape, 0 if it did not.
# TYPE tpp_redis_up gauge
tpp_redis_up 1
`,
		},
		{
			name:  "a failed source is left out and counted",
			fail:  map[string]bool{"store_usage": true},
			sweep: okSweep,
			names: []string{"tpp_store_used_bytes", "tpp_store_items", "tpp_scrape_errors_total"},
			want: `
# HELP tpp_scrape_errors_total Sources of state metrics that could not be read during a scrape, by source. The metrics of a failed source are left out of that scrape.
# TYPE tpp_scrape_errors_total counter
tpp_scrape_errors_total{source="store_usage"} 1
`,
		},
		{
			name:  "redis down is a value, not a scrape error",
			fail:  map[string]bool{"redis": true},
			sweep: okSweep,
			names: []string{"tpp_redis_up", "tpp_scrape_errors_total"},
			want: `
# HELP tpp_redis_up 1 if Redis answered a PING during this scrape, 0 if it did not.
# TYPE tpp_redis_up gauge
tpp_redis_up 0
`,
		},
		{
			name:  "no sweep yet reports none",
			names: []string{"tpp_sweep_last_run_timestamp_seconds", "tpp_sweep_last_duration_seconds", "tpp_sweep_last_success"},
			want:  ``,
		},
		{
			name:  "failed sweep",
			sweep: blob.SweepStatus{At: sweptAt, Took: time.Second, Err: errors.New("bucket gone")},
			names: []string{"tpp_sweep_last_success"},
			want: `
# HELP tpp_sweep_last_success 1 if the most recent blob sweep succeeded, 0 if it failed.
# TYPE tpp_sweep_last_success gauge
tpp_sweep_last_success 0
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newTestMetrics()
			m.SetState(fakeState(tt.fail, tt.sweep))
			if err := testutil.GatherAndCompare(m.gatherer(t.Context()), strings.NewReader(tt.want), tt.names...); err != nil {
				t.Errorf("gathered metrics differ:\n%v", err)
			}
		})
	}
}

// A State with no sources still reports the limits, and nothing it cannot
// read.
func TestStateMetricsWithoutSources(t *testing.T) {
	t.Parallel()

	m := newTestMetrics()
	m.SetState(State{BlobGroupLimit: 10})
	n, err := testutil.GatherAndCount(m.gatherer(t.Context()), "tpp_ws_connections", "tpp_redis_up", "tpp_blob_limit_bytes")
	if err != nil {
		t.Fatalf("GatherAndCount() error = %v", err)
	}
	if n != 2 {
		t.Errorf("series = %d, want 2 (the two blob limits only)", n)
	}
}

func TestEvents(t *testing.T) {
	t.Parallel()

	m := newTestMetrics()
	m.ConnectionOpened()
	m.ConnectionOpened()
	m.ConnectionClosed()
	m.MessageHandled(tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, tppv1.ErrorCode_ERROR_CODE_UNSPECIFIED, 3*time.Millisecond)
	m.MessageHandled(tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, tppv1.ErrorCode_ERROR_CODE_QUOTA_EXCEEDED, time.Millisecond)
	m.MessageHandled(tppv1.MessageType(987654), tppv1.ErrorCode_ERROR_CODE_UNSUPPORTED_MESSAGE, 0)
	m.MessageHandled(tppv1.MessageType(123456), tppv1.ErrorCode(4242), 0)
	m.PairingEnded("completed")
	m.EntryStored("inline", 100)
	m.EntryStored("chunked", 900)
	m.EntryServed(400, true)
	m.EntryServed(600, false)
	m.EntryEvicted(50)
	m.EntryRefused("quota")
	m.EntryUploadEnded("timed_out")
	m.ItemSaved(70)
	m.ItemDeleted()
	m.ItemRefused("full")
	m.ItemUploadEnded("completed")
	m.HTTPRequest("GET /admin/api/groups/{id}", http.StatusNotFound, time.Millisecond)
	m.HTTPRequest("", http.StatusNotFound, time.Millisecond)
	m.HTTPRequest("GET /healthz", 0, time.Millisecond)

	tests := []struct {
		name string
		got  float64
		want float64
	}{
		{"connections opened", testutil.ToFloat64(m.wsOpened), 2},
		{"connections closed", testutil.ToFloat64(m.wsClosed), 1},
		{"message ok", testutil.ToFloat64(m.wsMessages.WithLabelValues("entry_put_request", "ok")), 1},
		{"message error code", testutil.ToFloat64(m.wsMessages.WithLabelValues("entry_put_request", "quota_exceeded")), 1},
		{"unknown message types share one label", testutil.ToFloat64(m.wsMessages.WithLabelValues("unknown", "unsupported_message")), 1},
		{"unknown error codes share one label", testutil.ToFloat64(m.wsMessages.WithLabelValues("unknown", "unknown")), 1},
		{"pairing", testutil.ToFloat64(m.pairings.WithLabelValues("completed")), 1},
		{"entries put inline", testutil.ToFloat64(m.entriesPut.WithLabelValues("inline")), 1},
		{"entry bytes", testutil.ToFloat64(m.entryBytes), 1000},
		{"a chunked fetch counts once", testutil.ToFloat64(m.fetches), 1},
		{"fetched bytes", testutil.ToFloat64(m.fetchBytes), 1000},
		{"evicted", testutil.ToFloat64(m.evicted), 1},
		{"evicted bytes", testutil.ToFloat64(m.evictBytes), 50},
		{"refused", testutil.ToFloat64(m.refused.WithLabelValues("quota")), 1},
		{"entry upload", testutil.ToFloat64(m.uploads.WithLabelValues("entry", "timed_out")), 1},
		{"item upload", testutil.ToFloat64(m.uploads.WithLabelValues("item", "completed")), 1},
		{"items saved", testutil.ToFloat64(m.itemsSaved), 1},
		{"item bytes", testutil.ToFloat64(m.itemBytes), 70},
		{"items deleted", testutil.ToFloat64(m.itemsGone), 1},
		{"item refused", testutil.ToFloat64(m.itemRefused.WithLabelValues("full")), 1},
		{"http by pattern", testutil.ToFloat64(m.httpReqs.WithLabelValues("GET /admin/api/groups/{id}", "4xx")), 1},
		{"http with no route", testutil.ToFloat64(m.httpReqs.WithLabelValues("unmatched", "4xx")), 1},
		{"http status out of range", testutil.ToFloat64(m.httpReqs.WithLabelValues("GET /healthz", "unknown")), 1},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %v, want %v", tt.name, tt.got, tt.want)
		}
	}
	if n := testutil.CollectAndCount(m.wsDuration); n != 2 {
		t.Errorf("message duration series = %d, want 2 (entry_put_request and unknown)", n)
	}
}

func TestLabels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		got  string
		want string
	}{
		{"message type", messageTypeLabel(tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REJECT), "pairing_join_reject"},
		{"unspecified message type", messageTypeLabel(tppv1.MessageType_MESSAGE_TYPE_UNSPECIFIED), "unspecified"},
		{"unknown message type", messageTypeLabel(tppv1.MessageType(-1)), "unknown"},
		{"ok", resultLabel(tppv1.ErrorCode_ERROR_CODE_UNSPECIFIED), "ok"},
		{"error code", resultLabel(tppv1.ErrorCode_ERROR_CODE_JOIN_REJECTED), "join_rejected"},
		{"unknown error code", resultLabel(tppv1.ErrorCode(-7)), "unknown"},
		{"2xx", codeClass(204), "2xx"},
		{"5xx", codeClass(503), "5xx"},
		{"below range", codeClass(42), "unknown"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

// allowedLabels is every label name the relay's metrics may carry. A label
// that is not here is a new kind of information leaving the relay, and has
// to be thought about, not just added: no group, device, entry or item id,
// and nothing a client chose.
var allowedLabels = map[string]bool{
	"version": true, // tpp_build_info, go_info
	"type":    true, // a protocol message type
	"result":  true, // ok, an error code, or a package constant
	"path":    true, // inline, blob, chunked
	"reason":  true, // quota, too_large, full
	"kind":    true, // entry or item
	"route":   true, // a mux pattern, never a request path
	"code":    true, // an HTTP status class
	"scope":   true, // total or group
	"source":  true, // a state source's name
}

func TestEveryLabelIsAllowed(t *testing.T) {
	t.Parallel()

	m := newTestMetrics()
	m.SetState(fakeState(map[string]bool{"blob_usage": true}, blob.SweepStatus{At: time.Now()}))
	// One of every event, so every vector has a series to inspect.
	m.MessageHandled(tppv1.MessageType_MESSAGE_TYPE_HELLO_REQUEST, tppv1.ErrorCode_ERROR_CODE_UNSPECIFIED, 0)
	m.PairingEnded("rejected")
	m.EntryStored("blob", 1)
	m.EntryRefused("too_large")
	m.EntryUploadEnded("aborted")
	m.ItemRefused("too_large")
	m.HTTPRequest("GET /source", http.StatusFound, 0)

	families, err := m.gatherer(t.Context()).Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	seen := 0
	for _, f := range families {
		for _, metric := range f.GetMetric() {
			for _, l := range metric.GetLabel() {
				seen++
				if !allowedLabels[l.GetName()] {
					t.Errorf("%s carries label %q, which is not on the allowed list", f.GetName(), l.GetName())
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("no labels gathered at all; the test is not looking at anything")
	}
}
