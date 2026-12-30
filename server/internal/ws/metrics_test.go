package ws_test

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
	"github.com/Mark7888/two-place-paste/server/internal/ws"
)

// fakeMetrics records what the transport reports.
type fakeMetrics struct {
	mu       sync.Mutex
	opened   int
	closed   int
	messages map[string]int // "<type>/<code>"
	pairings map[string]int
}

func newFakeMetrics() *fakeMetrics {
	return &fakeMetrics{messages: map[string]int{}, pairings: map[string]int{}}
}

func (f *fakeMetrics) ConnectionOpened() { f.mu.Lock(); f.opened++; f.mu.Unlock() }
func (f *fakeMetrics) ConnectionClosed() { f.mu.Lock(); f.closed++; f.mu.Unlock() }

func (f *fakeMetrics) MessageHandled(typ tppv1.MessageType, code tppv1.ErrorCode, took time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if took < 0 {
		panic("negative handling time")
	}
	f.messages[typ.String()+"/"+code.String()]++
}

func (f *fakeMetrics) PairingEnded(result string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pairings[result]++
}

func (f *fakeMetrics) message(typ tppv1.MessageType, code tppv1.ErrorCode) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.messages[typ.String()+"/"+code.String()]
}

func (f *fakeMetrics) pairing(result string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pairings[result]
}

func (f *fakeMetrics) connections() (opened, closed int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opened, f.closed
}

func newMetricsHarness(t *testing.T) (*harness, *fakeMetrics) {
	t.Helper()
	m := newFakeMetrics()
	return newHarnessWithOptions(t, ws.Options{Logger: slog.New(slog.DiscardHandler), Metrics: m}), m
}

func TestMetricsCountMessagesAndConnections(t *testing.T) {
	t.Parallel()

	h, m := newMetricsHarness(t)
	laptop, _ := h.createGroup(t, "laptop")
	phone, _ := h.pair(t, laptop, "phone")

	// A type the server does not handle, and a frame that is no envelope.
	laptop.send("push-back", tppv1.MessageType_MESSAGE_TYPE_EPOCH_CHANGED, &tppv1.EpochChanged{Epoch: 9})
	laptop.awaitError()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := laptop.sock.Write(ctx, websocket.MessageBinary, []byte{0xff, 0xff, 0xff}); err != nil {
		t.Fatalf("write: %v", err)
	}
	laptop.awaitError()

	tests := []struct {
		name string
		typ  tppv1.MessageType
		code tppv1.ErrorCode
		want int
	}{
		{"group created", tppv1.MessageType_MESSAGE_TYPE_CREATE_GROUP_REQUEST, tppv1.ErrorCode_ERROR_CODE_UNSPECIFIED, 1},
		{"pairing started", tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_REQUEST, tppv1.ErrorCode_ERROR_CODE_UNSPECIFIED, 1},
		{"key uploaded", tppv1.MessageType_MESSAGE_TYPE_PAIRING_WRAPPED_KEY_UPLOAD, tppv1.ErrorCode_ERROR_CODE_UNSPECIFIED, 1},
		{"unsupported type", tppv1.MessageType_MESSAGE_TYPE_EPOCH_CHANGED, tppv1.ErrorCode_ERROR_CODE_UNSUPPORTED_MESSAGE, 1},
		{"undecodable frame", tppv1.MessageType_MESSAGE_TYPE_UNSPECIFIED, tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 1},
	}
	for _, tt := range tests {
		if got := m.message(tt.typ, tt.code); got != tt.want {
			t.Errorf("%s: MessageHandled(%s, %s) calls = %d, want %d", tt.name, tt.typ, tt.code, got, tt.want)
		}
	}
	if got := m.pairing(ws.PairingCompleted); got != 1 {
		t.Errorf("completed pairings = %d, want 1", got)
	}

	// The socket the phone joined on became its own: two sockets, two
	// devices, one group.
	if got, want := h.server.Stats(), (ws.Stats{Sockets: 2, Devices: 2, Groups: 1}); got != want {
		t.Errorf("Stats() = %+v, want %+v", got, want)
	}

	_ = laptop.sock.Close(websocket.StatusNormalClosure, "")
	_ = phone.sock.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return h.server.Stats() == ws.Stats{} })
	if opened, closed := m.connections(); opened != 2 || closed != 2 {
		t.Errorf("connections opened, closed = %d, %d; want 2, 2", opened, closed)
	}
}

func TestMetricsCountTurnedDownAndAbandonedJoins(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		reject bool
		want   string
	}{
		{"turned down by the inviter", true, ws.PairingRejected},
		{"abandoned by the joiner", false, ws.PairingAbandoned},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h, m := newMetricsHarness(t)
			laptop, _ := h.createGroup(t, "laptop")
			laptop.send("pair-start", tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_REQUEST, &tppv1.PairingStartRequest{})
			var start tppv1.PairingStartResponse
			laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_RESPONSE, &start)

			joiner := h.dial(t, "")
			joiner.send("join", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REQUEST, &tppv1.PairingJoinRequest{
				PairingToken: start.GetPairingToken(), DeviceName: "stranger", DevicePublicKey: []byte("pk"),
			})
			var notice tppv1.PairingJoinNotice
			laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_NOTICE, &notice)

			if tt.reject {
				laptop.send("reject", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REJECT, &tppv1.PairingJoinReject{
					PairingToken: start.GetPairingToken(), DeviceId: notice.GetDeviceId(),
				})
				laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REJECT, nil)
			} else if err := joiner.sock.Close(websocket.StatusNormalClosure, "cancelled"); err != nil {
				t.Fatalf("closing the joiner's socket: %v", err)
			}

			waitFor(t, func() bool { return m.pairing(tt.want) == 1 })
			if got := m.pairing(ws.PairingCompleted); got != 0 {
				t.Errorf("completed pairings = %d, want 0", got)
			}
		})
	}
}
