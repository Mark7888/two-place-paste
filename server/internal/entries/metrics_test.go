package entries_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Mark7888/two-place-paste/server/internal/blob"
	"github.com/Mark7888/two-place-paste/server/internal/entries"
	"github.com/Mark7888/two-place-paste/server/internal/quota"
)

// recordingMetrics writes down every call, in order.
type recordingMetrics struct {
	mu    sync.Mutex
	calls []string
}

func (r *recordingMetrics) add(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, fmt.Sprintf(format, args...))
}

func (r *recordingMetrics) EntryStored(path string, size int64) { r.add("stored %s %d", path, size) }
func (r *recordingMetrics) EntryServed(n int64, first bool)     { r.add("served %d %v", n, first) }
func (r *recordingMetrics) EntryEvicted(size int64)             { r.add("evicted %d", size) }
func (r *recordingMetrics) EntryRefused(reason string)          { r.add("refused %s", reason) }
func (r *recordingMetrics) EntryUploadEnded(result string)      { r.add("upload %s", result) }

// take returns the calls since the last take.
func (r *recordingMetrics) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.calls
	r.calls = nil
	return out
}

func TestMetricsReportEntryEvents(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	rec := &recordingMetrics{}
	now := time.Now().UTC()
	svc := entries.NewService(entries.NewMemoryStore(), blob.NewDisk(t.TempDir(), upMax), entries.Options{
		InlineMaxBytes:      upInline,
		MaxBytes:            upMax,
		SingleFrameMaxBytes: upFrame,
		ChunkBytes:          upChunk,
		UploadTTL:           time.Minute,
		Quota:               quota.NewMemory(quota.Options{Limits: quota.Limits{TotalBytes: 2000}}),
		Now:                 func() time.Time { return now },
		Logger:              slog.New(slog.DiscardHandler),
		Metrics:             rec,
	})

	put := func(id string, size int) error {
		_, err := svc.Put(ctx, "g", 1, id, int64(size), bytes.NewReader(body(size)))
		return err
	}
	begin := func(id string, size int) string {
		t.Helper()
		info, err := svc.BeginUpload(ctx, "g", "laptop", 1, id, int64(size))
		if err != nil {
			t.Fatalf("BeginUpload(%s) error = %v", id, err)
		}
		return info.Handle
	}

	steps := []struct {
		name string
		do   func() error
		want []string
	}{
		{
			name: "inline entry",
			do:   func() error { return put("small", 50) },
			want: []string{"stored inline 50"},
		},
		{
			name: "blob entry",
			do:   func() error { return put("medium", 500) },
			want: []string{"stored blob 500"},
		},
		{
			name: "whole fetch counts as the start of a read",
			do: func() error {
				_, _, err := svc.Fetch(ctx, "g", "medium")
				return err
			},
			want: []string{"served 500 true"},
		},
		{
			name: "latest inline entry is a read",
			do: func() error {
				_, err := svc.Put(ctx, "g", 1, "newest", 10, bytes.NewReader(body(10)))
				if err != nil {
					return err
				}
				_, _, err = svc.Latest(ctx, "g")
				return err
			},
			want: []string{"stored inline 10", "served 10 true"},
		},
		{
			name: "chunked upload",
			do: func() error {
				data := body(900)
				h := begin("big", len(data))
				for i := 0; i*upChunk < len(data); i++ {
					end := min((i+1)*upChunk, len(data))
					if _, err := svc.WriteChunk(ctx, "g", "laptop", h, uint32(i), data[i*upChunk:end]); err != nil { //nolint:gosec // small test index
						return err
					}
				}
				_, err := svc.CommitUpload(ctx, "g", "laptop", h, "big", 1, int64(len(data)))
				return err
			},
			want: []string{"upload completed", "stored chunked 900"},
		},
		{
			name: "ranged fetch counts the read once",
			do: func() error {
				for off := int64(0); off < 900; off += upChunk {
					if _, _, err := svc.FetchRange(ctx, "g", "big", off, 0); err != nil {
						return err
					}
				}
				return nil
			},
			want: []string{"served 400 true", "served 400 false", "served 100 false"},
		},
		{
			name: "aborted upload",
			do:   func() error { return svc.AbortUpload(ctx, "g", "laptop", begin("dropped", 300)) },
			want: []string{"upload aborted"},
		},
		{
			name: "eviction to make room",
			// 500 + 900 are held; 800 more needs the oldest, "medium", gone.
			do:   func() error { return put("another", 800) },
			want: []string{"evicted 500", "stored blob 800"},
		},
		{
			name: "too large",
			do:   func() error { return put("huge", upMax+1) },
			want: []string{"refused too_large"},
		},
		{
			name: "no room while an upload holds it",
			// Beginning a 1900-byte upload evicts both blobs left to make
			// room. An upload in progress cannot be evicted itself, so the
			// put after it has nowhere to go. The ledger evicts by expiry,
			// and a chunked entry's blob is filed for the longest upload
			// allowed on top of its lifetime, so "big" outlives "another".
			do: func() error {
				begin("pending", 1900)
				return put("blocked", 500)
			},
			want: []string{"evicted 800", "evicted 900", "refused quota"},
		},
		{
			name: "idle upload reaped",
			do: func() error {
				now = now.Add(2 * time.Minute)
				svc.ReapUploads(ctx, now)
				return nil
			},
			want: []string{"upload timed_out"},
		},
	}
	for _, st := range steps {
		// Each step a second later, so "latest" and "oldest" are decided.
		now = now.Add(time.Second)
		err := st.do()
		if err != nil && !errors.Is(err, entries.ErrTooLarge) && !errors.Is(err, entries.ErrQuotaExceeded) {
			t.Fatalf("%s: error = %v", st.name, err)
		}
		if got := rec.take(); !slices.Equal(got, st.want) {
			t.Errorf("%s: calls = %q, want %q", st.name, got, st.want)
		}
	}
}
