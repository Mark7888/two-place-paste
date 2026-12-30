// Package metrics exposes the relay's Prometheus metrics on a listener of
// their own (SPEC §4.7).
//
// The listener is off unless the operator turns it on, binds to loopback by
// default, and is never a route on the relay's own address: a reverse proxy
// in front of the relay cannot publish it by accident.
//
// Metrics are relay-wide. The server never sees content, content types or
// filenames (SPEC §2.3), and these metrics must not undo that by the back
// door: a label carries only a bounded, non-secret value — a message type, an
// error code, a route pattern, a result, a reason. Never a group or device id,
// a size, or anything a client chose. Labels a client could influence, such
// as a message type number, are folded into "unknown" when the relay does not
// know them, so a client cannot grow the label set either.
//
// Two kinds of metric live here. Event metrics (events.go) are counters and
// histograms the domain packages feed through small observer interfaces they
// declare themselves, so none of them imports Prometheus. State metrics
// (state.go) are read at scrape time from what the admin dashboard already
// reads.
package metrics

import (
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// namespace prefixes every metric of the relay's own.
const namespace = "tpp"

// Options configures New.
type Options struct {
	// Version describes the running build, for tpp_build_info.
	Version string

	// Logger receives scrape problems. Defaults to slog.Default().
	Logger *slog.Logger
}

// Metrics is the relay's registry of metrics, and the observer every domain
// package reports its events to. It is safe for concurrent use.
type Metrics struct {
	reg    *prometheus.Registry
	logger *slog.Logger

	// state is read on every scrape; nil until SetState.
	state *State

	scrapeErrors *prometheus.CounterVec

	events
}

// New returns a registry holding the Go runtime and process collectors, the
// build info and the event metrics.
//
// It uses a registry of its own rather than Prometheus' global one, so
// nothing a library registers globally ends up on the relay's endpoint, and
// tests do not share state.
func New(opts Options) *Metrics {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	m := &Metrics{
		reg:    prometheus.NewRegistry(),
		logger: logger,
		scrapeErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "scrape_errors_total",
			Help:      "Sources of state metrics that could not be read during a scrape, by source. The metrics of a failed source are left out of that scrape.",
		}, []string{"source"}),
	}
	buildInfo := prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace:   namespace,
		Name:        "build_info",
		Help:        "Always 1; the label describes the running build.",
		ConstLabels: prometheus.Labels{"version": opts.Version},
	})
	buildInfo.Set(1)

	m.events = newEvents()
	m.reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		buildInfo,
		m.scrapeErrors,
	)
	m.register(m.reg)
	return m
}

// SetState gives the registry the sources of its state metrics. It is called
// once, during startup, before the listener serves its first scrape.
func (m *Metrics) SetState(s State) {
	m.state = &s
}
