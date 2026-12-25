package entries

import "errors"

// Metrics is told what the entry service does, for the relay's Prometheus
// metrics (SPEC §4.7). It is called on the request path, so an
// implementation must not block. Sizes are ciphertext sizes, which the server
// knows anyway (SPEC §2.3); nothing passed to it identifies a group or an
// entry.
type Metrics interface {
	// EntryStored is called for every entry stored, with the path it took
	// (StoredInline, StoredBlob or StoredChunked) and its size.
	EntryStored(path string, size int64)

	// EntryServed is called whenever ciphertext is read out for a device.
	// first is true for the read that starts an entry: a whole fetch, or a
	// ranged fetch from offset zero.
	EntryServed(n int64, first bool)

	// EntryEvicted is called for every entry evicted to make room.
	EntryEvicted(size int64)

	// EntryRefused is called when an entry is refused for want of room
	// (RefusedQuota) or for being too large (RefusedTooLarge).
	EntryRefused(reason string)

	// EntryUploadEnded is called once for every chunked upload, with how it
	// ended.
	EntryUploadEnded(result string)
}

// The paths EntryStored reports.
const (
	StoredInline  = "inline"
	StoredBlob    = "blob"
	StoredChunked = "chunked"
)

// The reasons EntryRefused reports.
const (
	RefusedQuota    = "quota"
	RefusedTooLarge = "too_large"
)

// The results EntryUploadEnded reports.
const (
	UploadCompleted = "completed"
	// UploadAborted is the client giving up, or its group being re-keyed
	// under it.
	UploadAborted  = "aborted"
	UploadTimedOut = "timed_out"
	// UploadFailed is the relay failing to write or commit it.
	UploadFailed   = "failed"
	UploadPurged   = "purged"
	UploadShutdown = "shutdown"
)

// noMetrics is the Metrics of a service built without one.
type noMetrics struct{}

func (noMetrics) EntryStored(string, int64) {}
func (noMetrics) EntryServed(int64, bool)   {}
func (noMetrics) EntryEvicted(int64)        {}
func (noMetrics) EntryRefused(string)       {}
func (noMetrics) EntryUploadEnded(string)   {}

// observeRefusal reports err if it refused an entry for its size or for want
// of room. Any other failure is not a refusal and is left alone.
func (s *Service) observeRefusal(err error) {
	switch {
	case errors.Is(err, ErrQuotaExceeded):
		s.metrics.EntryRefused(RefusedQuota)
	case errors.Is(err, ErrTooLarge):
		s.metrics.EntryRefused(RefusedTooLarge)
	}
}
