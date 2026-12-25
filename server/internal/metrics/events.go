package metrics

import (
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
)

// Label values for what a client controls, or a request the relay could not
// place. Using one value for all of them keeps the label set bounded.
const (
	labelUnknown   = "unknown"
	labelUnmatched = "unmatched"
	labelOK        = "ok"
)

// wsBuckets are the WebSocket handlers' latency buckets, in seconds. They
// start finer than Prometheus' defaults, because most requests are one Redis
// round trip, and still reach 10 s for a chunk written to S3.
var wsBuckets = []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// messageTypes and errorCodes map every enum value the relay knows to its
// label, worked out once: "ENTRY_PUT_REQUEST" for the type is
// "entry_put_request", and so on.
var (
	messageTypes = enumLabels(tppv1.MessageType_name, "MESSAGE_TYPE_")
	errorCodes   = enumLabels(tppv1.ErrorCode_name, "ERROR_CODE_")
)

func enumLabels(names map[int32]string, prefix string) map[int32]string {
	out := make(map[int32]string, len(names))
	for n, name := range names {
		out[n] = strings.ToLower(strings.TrimPrefix(name, prefix))
	}
	return out
}

// messageTypeLabel is the label of a message type. A number the relay does
// not know is "unknown": the type comes from the client, and its raw number
// would let a client add series.
func messageTypeLabel(t tppv1.MessageType) string {
	if l, ok := messageTypes[int32(t)]; ok {
		return l
	}
	return labelUnknown
}

// resultLabel is the label of a handler's outcome: "ok", or the error code
// it answered with.
func resultLabel(code tppv1.ErrorCode) string {
	if code == tppv1.ErrorCode_ERROR_CODE_UNSPECIFIED {
		return labelOK
	}
	if l, ok := errorCodes[int32(code)]; ok {
		return l
	}
	return labelUnknown
}

// codeClass is an HTTP status as its class, "2xx" to "5xx".
func codeClass(code int) string {
	if code < 100 || code > 599 {
		return labelUnknown
	}
	return strconv.Itoa(code/100) + "xx"
}

// events are the counters and histograms the domain packages feed.
type events struct {
	wsOpened    prometheus.Counter
	wsClosed    prometheus.Counter
	wsMessages  *prometheus.CounterVec
	wsDuration  *prometheus.HistogramVec
	pairings    *prometheus.CounterVec
	entriesPut  *prometheus.CounterVec
	entryBytes  prometheus.Counter
	fetches     prometheus.Counter
	fetchBytes  prometheus.Counter
	evicted     prometheus.Counter
	evictBytes  prometheus.Counter
	refused     *prometheus.CounterVec
	uploads     *prometheus.CounterVec
	itemsSaved  prometheus.Counter
	itemBytes   prometheus.Counter
	itemsGone   prometheus.Counter
	itemRefused *prometheus.CounterVec
	httpReqs    *prometheus.CounterVec
	httpTime    *prometheus.HistogramVec
}

func newEvents() events {
	counter := func(name, help string) prometheus.Counter {
		return prometheus.NewCounter(prometheus.CounterOpts{Namespace: namespace, Name: name, Help: help})
	}
	counterVec := func(name, help string, labels ...string) *prometheus.CounterVec {
		return prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: namespace, Name: name, Help: help}, labels)
	}
	return events{
		wsOpened: counter("ws_connections_opened_total", "WebSocket connections accepted."),
		wsClosed: counter("ws_connections_closed_total", "WebSocket connections that ended."),
		wsMessages: counterVec("ws_messages_total",
			`WebSocket requests handled, by message type and result ("ok" or the error code answered).`,
			"type", "result"),
		wsDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace,
			Name:      "ws_message_duration_seconds",
			Help:      "Time spent handling a WebSocket request, by message type.",
			Buckets:   wsBuckets,
		}, []string{"type"}),
		pairings: counterVec("pairings_total",
			`Pairings that ended, by result: "completed", "rejected" by the inviting device, or "abandoned" by the joining one.`,
			"result"),
		entriesPut: counterVec("entries_put_total",
			`Clipboard entries stored, by path: "inline" in Redis, "blob" in one frame, or "chunked".`,
			"path"),
		entryBytes: counter("entries_put_bytes_total", "Ciphertext bytes of the clipboard entries stored."),
		fetches:    counter("entries_fetched_total", "Clipboard entries whose ciphertext was sent to a device; a chunked fetch counts once."),
		fetchBytes: counter("entries_fetched_bytes_total", "Ciphertext bytes of clipboard entries sent to devices."),
		evicted:    counter("entries_evicted_total", "Clipboard entries evicted early to stay within a storage limit."),
		evictBytes: counter("entries_evicted_bytes_total", "Ciphertext bytes of the clipboard entries evicted early."),
		refused: counterVec("entries_refused_total",
			`Clipboard entries refused, by reason: "quota" when no room could be made, "too_large" for one above a limit.`,
			"reason"),
		uploads: counterVec("uploads_total",
			`Chunked uploads that ended, by kind ("entry" or "item") and result.`,
			"kind", "result"),
		itemsSaved: counter("store_items_saved_total", "Store items saved."),
		itemBytes:  counter("store_saved_bytes_total", "Ciphertext bytes of the store items saved."),
		itemsGone:  counter("store_items_deleted_total", "Store items deleted by a device."),
		itemRefused: counterVec("store_saves_refused_total",
			`Store saves refused, by reason: "full" for a store or volume without room, "too_large" for an item above a limit.`,
			"reason"),
		httpReqs: counterVec("http_requests_total",
			"HTTP requests served by the relay, by route pattern and status class. WebSocket connections are counted by tpp_ws_connections_opened_total instead.",
			"route", "code"),
		httpTime: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace,
			Name:      "http_request_duration_seconds",
			Help:      "Time spent serving an HTTP request, by route pattern.",
			Buckets:   prometheus.DefBuckets,
		}, []string{"route"}),
	}
}

func (e *events) register(reg prometheus.Registerer) {
	reg.MustRegister(
		e.wsOpened, e.wsClosed, e.wsMessages, e.wsDuration, e.pairings,
		e.entriesPut, e.entryBytes, e.fetches, e.fetchBytes, e.evicted, e.evictBytes,
		e.refused, e.uploads, e.itemsSaved, e.itemBytes, e.itemsGone, e.itemRefused,
		e.httpReqs, e.httpTime,
	)
}

// The methods below implement the observer interfaces that ws, entries,
// items and httpapi declare. The string arguments are those packages' own
// constants, never a client's value.

// ConnectionOpened counts an accepted WebSocket connection.
func (e *events) ConnectionOpened() { e.wsOpened.Inc() }

// ConnectionClosed counts a WebSocket connection that ended.
func (e *events) ConnectionClosed() { e.wsClosed.Inc() }

// MessageHandled counts one WebSocket request and its handling time.
func (e *events) MessageHandled(typ tppv1.MessageType, code tppv1.ErrorCode, took time.Duration) {
	t := messageTypeLabel(typ)
	e.wsMessages.WithLabelValues(t, resultLabel(code)).Inc()
	e.wsDuration.WithLabelValues(t).Observe(took.Seconds())
}

// PairingEnded counts a pairing that ended with result.
func (e *events) PairingEnded(result string) { e.pairings.WithLabelValues(result).Inc() }

// EntryStored counts a clipboard entry stored by path, and its size.
func (e *events) EntryStored(path string, size int64) {
	e.entriesPut.WithLabelValues(path).Inc()
	e.entryBytes.Add(float64(size))
}

// EntryServed counts ciphertext sent to a device. first is true for the
// read that starts an entry, so a fetch in several chunks counts once.
func (e *events) EntryServed(n int64, first bool) {
	if first {
		e.fetches.Inc()
	}
	e.fetchBytes.Add(float64(n))
}

// EntryEvicted counts an entry evicted to make room, and its size.
func (e *events) EntryEvicted(size int64) {
	e.evicted.Inc()
	e.evictBytes.Add(float64(size))
}

// EntryRefused counts an entry refused for reason.
func (e *events) EntryRefused(reason string) { e.refused.WithLabelValues(reason).Inc() }

// EntryUploadEnded counts a chunked entry upload that ended with result.
func (e *events) EntryUploadEnded(result string) { e.uploads.WithLabelValues("entry", result).Inc() }

// ItemSaved counts a store item saved, and its size.
func (e *events) ItemSaved(size int64) {
	e.itemsSaved.Inc()
	e.itemBytes.Add(float64(size))
}

// ItemDeleted counts a store item a device deleted.
func (e *events) ItemDeleted() { e.itemsGone.Inc() }

// ItemRefused counts a store save refused for reason.
func (e *events) ItemRefused(reason string) { e.itemRefused.WithLabelValues(reason).Inc() }

// ItemUploadEnded counts a chunked store upload that ended with result.
func (e *events) ItemUploadEnded(result string) { e.uploads.WithLabelValues("item", result).Inc() }

// HTTPRequest counts one HTTP request by the pattern that served it. An
// empty pattern is a request no route matched.
func (e *events) HTTPRequest(route string, code int, took time.Duration) {
	if route == "" {
		route = labelUnmatched
	}
	e.httpReqs.WithLabelValues(route, codeClass(code)).Inc()
	e.httpTime.WithLabelValues(route).Observe(took.Seconds())
}
