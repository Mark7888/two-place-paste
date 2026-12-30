package items_test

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
	"github.com/Mark7888/two-place-paste/server/internal/items"
	"github.com/Mark7888/two-place-paste/server/internal/store"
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

func (r *recordingMetrics) ItemSaved(size int64)          { r.add("saved %d", size) }
func (r *recordingMetrics) ItemDeleted()                  { r.add("deleted") }
func (r *recordingMetrics) ItemRefused(reason string)     { r.add("refused %s", reason) }
func (r *recordingMetrics) ItemUploadEnded(result string) { r.add("upload %s", result) }

func (r *recordingMetrics) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.calls
	r.calls = nil
	return out
}

func TestMetricsReportStoreEvents(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	reg := store.NewMemoryStore()
	group := newGroup(t, reg, store.NewToken{})
	if err := reg.SetGroupStore(ctx, group, true); err != nil {
		t.Fatalf("SetGroupStore() error = %v", err)
	}
	clk := &clock{now: time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)}
	rec := &recordingMetrics{}
	svc := items.New(items.Options{
		Registry: reg,
		Blobs:    blob.NewDisk(t.TempDir(), 1<<20),
		Config: items.Config{
			MaxGroupBytes: 1 << 20, MaxItemBytes: 16, MaxGroupItems: 2,
			ChunkBytes: 4, SingleFrameMaxBytes: 8, UploadTTL: time.Minute,
		},
		Logger:  slog.New(slog.DiscardHandler),
		Now:     clk.Now,
		Metrics: rec,
	})

	putOne := func(item string, size int) error {
		req := putReq(item, "", int64(size))
		req.Ciphertext = bytes.Repeat([]byte{9}, size)
		_, err := svc.Put(ctx, group, "laptop", req)
		return err
	}

	steps := []struct {
		name string
		do   func() error
		want []string
	}{
		{
			name: "saved in one frame",
			do:   func() error { return putOne("one", 5) },
			want: []string{"saved 5"},
		},
		{
			name: "saved in chunks",
			do: func() error {
				info, err := svc.BeginUpload(ctx, group, "laptop", "two", 1, 6)
				if err != nil {
					return err
				}
				for i, chunk := range []string{"abcd", "ef"} {
					if _, err := svc.WriteChunk(ctx, group, "laptop", info.Handle, uint32(i), []byte(chunk)); err != nil { //nolint:gosec // small test index
						return err
					}
				}
				_, err = svc.Put(ctx, group, "laptop", putReq("two", info.Handle, 6))
				return err
			},
			want: []string{"upload completed", "saved 6"},
		},
		{
			name: "store full",
			do:   func() error { return putOne("three", 1) },
			want: []string{"refused full"},
		},
		{
			name: "deleted",
			do:   func() error { return svc.Delete(ctx, group, "phone", "one") },
			want: []string{"deleted"},
		},
		{
			name: "too large",
			do: func() error {
				_, err := svc.BeginUpload(ctx, group, "laptop", "huge", 1, 17)
				return err
			},
			want: []string{"refused too_large"},
		},
		{
			name: "aborted upload",
			do: func() error {
				info, err := svc.BeginUpload(ctx, group, "laptop", "dropped", 1, 6)
				if err != nil {
					return err
				}
				return svc.AbortUpload(ctx, group, "laptop", info.Handle)
			},
			want: []string{"upload aborted"},
		},
		{
			name: "not a refusal",
			do:   func() error { return putOne("bad id!", 1) },
			want: nil,
		},
	}
	for _, st := range steps {
		err := st.do()
		if err != nil && !errors.Is(err, store.ErrStoreFull) && !errors.Is(err, items.ErrTooLarge) && !errors.Is(err, items.ErrInvalid) {
			t.Fatalf("%s: error = %v", st.name, err)
		}
		if got := rec.take(); !slices.Equal(got, st.want) {
			t.Errorf("%s: calls = %q, want %q", st.name, got, st.want)
		}
	}
}
