package items

import (
	"errors"

	"github.com/Mark7888/two-place-paste/server/internal/store"
)

// Metrics is told what the store does, for the relay's Prometheus metrics
// (SPEC §4.7). It is called on the request path, so an implementation must
// not block. Nothing passed to it identifies a group or an item.
type Metrics interface {
	// ItemSaved is called for every item saved, with its blob's size.
	ItemSaved(size int64)

	// ItemDeleted is called for every item a device deletes.
	ItemDeleted()

	// ItemRefused is called when a save is refused for want of room
	// (RefusedFull) or for being too large (RefusedTooLarge).
	ItemRefused(reason string)

	// ItemUploadEnded is called once for every chunked upload, with how it
	// ended. The results are the same words the entry service reports.
	ItemUploadEnded(result string)
}

// The reasons ItemRefused reports.
const (
	RefusedFull     = "full"
	RefusedTooLarge = "too_large"
)

// The results ItemUploadEnded reports.
const (
	// UploadCompleted is a blob uploaded in full. The save it was for can
	// still be refused at commit, which ItemSaved not being called shows.
	UploadCompleted = "completed"
	UploadAborted   = "aborted"
	UploadTimedOut  = "timed_out"
	UploadFailed    = "failed"
	// UploadPurged is an upload into a store that was emptied.
	UploadPurged   = "purged"
	UploadShutdown = "shutdown"
)

// noMetrics is the Metrics of a service built without one.
type noMetrics struct{}

func (noMetrics) ItemSaved(int64)        {}
func (noMetrics) ItemDeleted()           {}
func (noMetrics) ItemRefused(string)     {}
func (noMetrics) ItemUploadEnded(string) {}

// observeRefusal reports err if it refused a save for its size or for want
// of room. Any other failure is not a refusal and is left alone.
func (s *Service) observeRefusal(err error) {
	switch {
	case errors.Is(err, store.ErrStoreFull), errors.Is(err, ErrStorageFull):
		s.metrics.ItemRefused(RefusedFull)
	case errors.Is(err, ErrTooLarge):
		s.metrics.ItemRefused(RefusedTooLarge)
	}
}
