package metrics

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Mark7888/two-place-paste/server/internal/blob"
	"github.com/Mark7888/two-place-paste/server/internal/quota"
	"github.com/Mark7888/two-place-paste/server/internal/store"
)

// stateTimeout bounds how long one scrape spends reading its sources. A
// scrape that outlives it reports the slow source as an error rather than
// holding a Prometheus scrape open.
const stateTimeout = 5 * time.Second

// Live is what the relay's connections look like right now.
type Live struct {
	// Sockets is every open WebSocket, authenticated or not.
	Sockets int
	// Devices is the devices holding an authenticated socket.
	Devices int
	// Groups is the groups with at least one device online.
	Groups int
}

// State is where the state metrics come from. Every field is optional: a nil
// source leaves its metrics out.
//
// These are the sources the admin dashboard reads too; the metrics only show
// them in Prometheus' terms.
type State struct {
	// Live reports the open connections.
	Live func() Live

	// BlobUsage and Evictions report blob storage, from the storage ledger.
	BlobUsage func(ctx context.Context) (quota.Usage, error)
	Evictions func(ctx context.Context) (quota.Evictions, error)

	// StoreUsage reports every group's store together.
	StoreUsage func(ctx context.Context) (store.ItemUsage, error)

	// Uploads reports the chunked entry uploads in progress and the bytes
	// they hold reserved.
	Uploads func() (count int, reserved int64)

	// Sweep reports the most recent blob sweep.
	Sweep func() blob.SweepStatus

	// RedisPing checks that Redis answers.
	RedisPing func(ctx context.Context) error

	// The configured limits, in bytes. Zero is unlimited. StoreGroupLimit is
	// the default a tag or a group can override.
	BlobTotalLimit  int64
	BlobGroupLimit  int64
	StoreTotalLimit int64
	StoreGroupLimit int64
}

// gauge describes one of the state metrics.
func gauge(name, help string, labels ...string) *prometheus.Desc {
	return prometheus.NewDesc(prometheus.BuildFQName(namespace, "", name), help, labels, nil)
}

// The descriptions of the state metrics.
var (
	descSockets   = gauge("ws_connections", "Open WebSocket connections, authenticated or not.")
	descDevices   = gauge("ws_devices_online", "Devices holding an authenticated WebSocket.")
	descGroups    = gauge("ws_groups_online", "Groups with at least one device online.")
	descBlobBytes = gauge("blob_used_bytes", "Ciphertext bytes held in the blob backend for live clipboard entries, including uploads in progress.")
	descBlobCount = gauge("blob_entries", "Clipboard entries held in the blob backend, including uploads in progress.")
	descBlobLimit = gauge("blob_limit_bytes",
		`Configured blob storage limit in bytes, by scope: "total" across the relay or the default per "group". 0 is unlimited.`, "scope")
	descEvictCount  = gauge("blob_evicted_entries_24h", "Clipboard entries evicted early over the last 24 hours, as the admin dashboard shows them. Use tpp_entries_evicted_total for rates.")
	descEvictBytes  = gauge("blob_evicted_bytes_24h", "Ciphertext bytes evicted early over the last 24 hours.")
	descStoreBytes  = gauge("store_used_bytes", "Bytes held by every group's store together, counting blobs and item records.")
	descStoreItems  = gauge("store_items", "Items held by every group's store together.")
	descStoreLimit  = gauge("store_limit_bytes", `Configured store limit in bytes, by scope: "total" across the relay or the default per "group". 0 is unlimited.`, "scope")
	descUploads     = gauge("uploads_in_progress", "Chunked clipboard entry uploads in progress.")
	descReserved    = gauge("uploads_reserved_bytes", "Blob storage bytes reserved by chunked clipboard entry uploads in progress.")
	descSweepAt     = gauge("sweep_last_run_timestamp_seconds", "Unix time the most recent blob sweep started.")
	descSweepTook   = gauge("sweep_last_duration_seconds", "How long the most recent blob sweep ran.")
	descSweepOK     = gauge("sweep_last_success", "1 if the most recent blob sweep succeeded, 0 if it failed.")
	descRedisUp     = gauge("redis_up", "1 if Redis answered a PING during this scrape, 0 if it did not.")
	allStateMetrics = []*prometheus.Desc{
		descSockets, descDevices, descGroups, descBlobBytes, descBlobCount, descBlobLimit,
		descEvictCount, descEvictBytes, descStoreBytes, descStoreItems, descStoreLimit,
		descUploads, descReserved, descSweepAt, descSweepTook, descSweepOK, descRedisUp,
	}
)

// snapshot reads every source once and returns a registry holding what it
// read, to be gathered with the long-lived one.
//
// The sources are read here, with the scrape's context, rather than in a
// collector's Collect, which gets no context and would leave a slow Redis
// holding the scrape for as long as it liked.
func (m *Metrics) snapshot(ctx context.Context) prometheus.Gatherer {
	ctx, cancel := context.WithTimeout(ctx, stateTimeout)
	defer cancel()

	s := m.state
	var out []prometheus.Metric
	add := func(desc *prometheus.Desc, v float64, labels ...string) {
		out = append(out, prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, v, labels...))
	}
	failed := func(source string, err error) {
		m.scrapeErrors.WithLabelValues(source).Inc()
		m.logger.WarnContext(ctx, "metrics source could not be read", slog.String("source", source), slog.Any("error", err))
	}

	if s.Live != nil {
		l := s.Live()
		add(descSockets, float64(l.Sockets))
		add(descDevices, float64(l.Devices))
		add(descGroups, float64(l.Groups))
	}
	add(descBlobLimit, float64(s.BlobTotalLimit), "total")
	add(descBlobLimit, float64(s.BlobGroupLimit), "group")
	add(descStoreLimit, float64(s.StoreTotalLimit), "total")
	add(descStoreLimit, float64(s.StoreGroupLimit), "group")
	if s.BlobUsage != nil {
		if u, err := s.BlobUsage(ctx); err != nil {
			failed("blob_usage", err)
		} else {
			add(descBlobBytes, float64(u.Bytes))
			add(descBlobCount, float64(u.Entries))
		}
	}
	if s.Evictions != nil {
		if ev, err := s.Evictions(ctx); err != nil {
			failed("evictions", err)
		} else {
			add(descEvictCount, float64(ev.Count))
			add(descEvictBytes, float64(ev.Bytes))
		}
	}
	if s.StoreUsage != nil {
		if u, err := s.StoreUsage(ctx); err != nil {
			failed("store_usage", err)
		} else {
			add(descStoreBytes, float64(u.Bytes))
			add(descStoreItems, float64(u.Items))
		}
	}
	if s.Uploads != nil {
		n, reserved := s.Uploads()
		add(descUploads, float64(n))
		add(descReserved, float64(reserved))
	}
	// Before the first sweep finishes there is nothing to report, and a
	// zero timestamp would read as a sweep in 1970.
	if s.Sweep != nil {
		if st := s.Sweep(); !st.At.IsZero() {
			add(descSweepAt, float64(st.At.UnixNano())/1e9)
			add(descSweepTook, st.Took.Seconds())
			ok := 1.0
			if st.Err != nil {
				ok = 0
			}
			add(descSweepOK, ok)
		}
	}
	// Redis being down is the thing this metric reports, so it is a value
	// of 0 rather than a scrape error.
	if s.RedisPing != nil {
		up := 1.0
		if err := s.RedisPing(ctx); err != nil {
			up = 0
			m.logger.WarnContext(ctx, "metrics: redis did not answer", slog.Any("error", err))
		}
		add(descRedisUp, up)
	}

	reg := prometheus.NewRegistry()
	reg.MustRegister(constCollector(out))
	return reg
}

// constCollector hands out metrics already read. It describes every state
// metric, whether or not this scrape read it, so the registry checks the
// ones it does hand out against their descriptions.
type constCollector []prometheus.Metric

func (c constCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range allStateMetrics {
		ch <- d
	}
}

func (c constCollector) Collect(ch chan<- prometheus.Metric) {
	for _, m := range c {
		ch <- m
	}
}
