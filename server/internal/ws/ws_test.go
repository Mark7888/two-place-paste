package ws_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
	"github.com/Mark7888/two-place-paste/server/internal/blob"
	"github.com/Mark7888/two-place-paste/server/internal/entries"
	"github.com/Mark7888/two-place-paste/server/internal/quota"
	"github.com/Mark7888/two-place-paste/server/internal/store"
	"github.com/Mark7888/two-place-paste/server/internal/ws"
)

// Small limits keep the tests fast while exercising both storage paths: the
// ratio is what matters, not the absolute size.
const (
	testInlineMax = 64
	testFrameMax  = 1024
	testChunk     = 512
	testMaxBytes  = 4096
)

type harness struct {
	url     string
	store   store.Store
	entries *entries.Service
	server  *ws.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWithOptions(t, ws.Options{Logger: slog.New(slog.DiscardHandler)})
}

func newHarnessWithOptions(t *testing.T, opts ws.Options) *harness {
	t.Helper()
	return newHarnessWithQuota(t, opts, nil)
}

// newHarnessWithQuota wires a storage ledger in and routes its evictions to
// the transport, the way cmd/tpp does.
func newHarnessWithQuota(t *testing.T, opts ws.Options, ledger quota.Ledger) *harness {
	t.Helper()

	st := store.NewMemoryStore()
	var server *ws.Server
	svc := entries.NewService(entries.NewMemoryStore(), blob.NewDisk(t.TempDir(), testMaxBytes), entries.Options{
		InlineMaxBytes:      testInlineMax,
		MaxBytes:            testMaxBytes,
		SingleFrameMaxBytes: testFrameMax,
		ChunkBytes:          testChunk,
		Quota:               ledger,
		OnEvict: func(ctx context.Context, groupID, entryID string) {
			server.AnnounceEviction(ctx, groupID, entryID)
		},
		Logger: slog.New(slog.DiscardHandler),
	})
	server = ws.New(st, svc, opts)

	mux := http.NewServeMux()
	server.Register(mux)
	httpSrv := httptest.NewServer(mux)
	t.Cleanup(httpSrv.Close)

	return &harness{
		url:     "ws" + strings.TrimPrefix(httpSrv.URL, "http") + ws.DefaultPath,
		store:   st,
		entries: svc,
		server:  server,
	}
}

// waitFor polls until cond holds. A socket closing is observed by the server
// on its own goroutine, so a test that depends on the server having noticed
// has to wait for it rather than assume it.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the server to catch up")
		}
		time.Sleep(time.Millisecond)
	}
}

func (h *harness) token(t *testing.T) string {
	t.Helper()
	tok, err := h.store.CreateToken(context.Background(), "test")
	if err != nil {
		t.Fatalf("CreateToken() error = %v", err)
	}
	return tok.Value
}

// client is a protocol client good enough to drive the server: one reader
// goroutine fans every envelope into a channel, and the helpers below pick out
// the response or event they are waiting for.
type client struct {
	t    *testing.T
	sock *websocket.Conn
	in   chan *tppv1.Envelope
	errs chan error

	// pending holds envelopes that arrived while a helper was waiting for a
	// different type. Nothing is discarded: a response and the events the same
	// request produced arrive in whatever order the server queued them.
	pending []*tppv1.Envelope
}

func (h *harness) dial(t *testing.T, deviceID string) *client {
	t.Helper()

	query := url.Values{}
	if deviceID != "" {
		query.Set("device_id", deviceID)
	}
	return h.dialQuery(t, query)
}

// dialQuery connects with the given query parameters on the WebSocket URL.
func (h *harness) dialQuery(t *testing.T, query url.Values) *client {
	t.Helper()

	url := h.url
	if len(query) > 0 {
		url += "?" + query.Encode()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	sock, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	sock.SetReadLimit(testMaxBytes + (64 << 10))

	c := &client{t: t, sock: sock, in: make(chan *tppv1.Envelope, 32), errs: make(chan error, 1)}
	t.Cleanup(func() { _ = sock.CloseNow() })

	go func() {
		for {
			typ, data, err := sock.Read(context.Background())
			if err != nil {
				select {
				case c.errs <- err:
				default:
				}
				close(c.in)
				return
			}
			if typ != websocket.MessageBinary {
				continue
			}
			var env tppv1.Envelope
			if err := proto.Unmarshal(data, &env); err != nil {
				continue
			}
			c.in <- &env
		}
	}()
	return c
}

func (c *client) send(id string, typ tppv1.MessageType, msg proto.Message) {
	c.t.Helper()

	payload, err := proto.Marshal(msg)
	if err != nil {
		c.t.Fatalf("marshal payload: %v", err)
	}
	frame, err := proto.Marshal(&tppv1.Envelope{Id: id, Type: typ, Payload: payload})
	if err != nil {
		c.t.Fatalf("marshal envelope: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.sock.Write(ctx, websocket.MessageBinary, frame); err != nil {
		c.t.Fatalf("write frame: %v", err)
	}
}

// await returns the next envelope of the given type, ignoring anything else
// that arrives first: server-pushed events interleave with responses by
// design.
func (c *client) await(typ tppv1.MessageType, into proto.Message) *tppv1.Envelope {
	c.t.Helper()

	unmarshal := func(env *tppv1.Envelope) *tppv1.Envelope {
		if into != nil {
			if err := proto.Unmarshal(env.GetPayload(), into); err != nil {
				c.t.Fatalf("unmarshal %s: %v", typ, err)
			}
		}
		return env
	}

	for i, env := range c.pending {
		if env.GetType() == typ {
			c.pending = append(c.pending[:i], c.pending[i+1:]...)
			return unmarshal(env)
		}
	}

	deadline := time.After(10 * time.Second)
	for {
		select {
		case env, ok := <-c.in:
			if !ok {
				c.t.Fatalf("connection closed while waiting for %s", typ)
			}
			if env.GetType() != typ {
				c.pending = append(c.pending, env)
				continue
			}
			return unmarshal(env)
		case <-deadline:
			c.t.Fatalf("timed out waiting for %s", typ)
		}
	}
}

func (c *client) awaitError() *tppv1.Error {
	c.t.Helper()
	var e tppv1.Error
	c.await(tppv1.MessageType_MESSAGE_TYPE_ERROR, &e)
	return &e
}

// awaitClose waits for the server to close the socket.
func (c *client) awaitClose() error {
	c.t.Helper()

	select {
	case err := <-c.errs:
		return err
	case <-time.After(10 * time.Second):
		c.t.Fatal("timed out waiting for the connection to close")
		return nil
	}
}

// createGroup runs SPEC §3.1 step 4 on a fresh unauthenticated connection.
func (h *harness) createGroup(t *testing.T, name string) (*client, *tppv1.CreateGroupResponse) {
	t.Helper()

	c := h.dial(t, "")
	c.send("create-1", tppv1.MessageType_MESSAGE_TYPE_CREATE_GROUP_REQUEST, &tppv1.CreateGroupRequest{
		Token:           h.token(t),
		DevicePublicKey: []byte("pk-" + name),
		WrappedGroupKey: []byte("wrapped-" + name),
		DeviceName:      name,
	})
	var resp tppv1.CreateGroupResponse
	c.await(tppv1.MessageType_MESSAGE_TYPE_CREATE_GROUP_RESPONSE, &resp)
	return c, &resp
}

// pair runs the whole of SPEC §3.2 and returns the joiner's connection and
// completion message.
func (h *harness) pair(t *testing.T, inviter *client, name string) (*client, *tppv1.PairingComplete) {
	t.Helper()

	inviter.send("pair-start", tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_REQUEST, &tppv1.PairingStartRequest{})
	var start tppv1.PairingStartResponse
	inviter.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_RESPONSE, &start)
	if start.GetPairingToken() == "" || start.GetExpiresAtUnixMs() <= time.Now().UnixMilli() {
		t.Fatalf("PairingStartResponse = %+v, want a token with a future expiry", &start)
	}

	joiner := h.dial(t, "")
	joiner.send("pair-join", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REQUEST, &tppv1.PairingJoinRequest{
		PairingToken:    start.GetPairingToken(),
		DeviceName:      name,
		DevicePublicKey: []byte("pk-" + name),
	})

	var notice tppv1.PairingJoinNotice
	inviter.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_NOTICE, &notice)
	if notice.GetDeviceName() != name || string(notice.GetDevicePublicKey()) != "pk-"+name {
		t.Fatalf("PairingJoinNotice = %+v, want the joiner's name and key echoed", &notice)
	}

	inviter.send("pair-key", tppv1.MessageType_MESSAGE_TYPE_PAIRING_WRAPPED_KEY_UPLOAD, &tppv1.PairingWrappedKeyUpload{
		PairingToken:    start.GetPairingToken(),
		DeviceId:        notice.GetDeviceId(),
		WrappedGroupKey: []byte("wrapped-for-" + name),
	})

	var complete tppv1.PairingComplete
	joiner.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, &complete)
	return joiner, &complete
}

// TestProtocolEndToEnd is the acceptance path of ROADMAP P3: create a group,
// pair a second device, put an entry, have the second device read it, rekey,
// and watch the revoked device's socket close.
func TestProtocolEndToEnd(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	laptop, created := h.createGroup(t, "laptop")
	if created.GetGroupId() == "" || created.GetDeviceId() == "" || created.GetEpoch() != 1 {
		t.Fatalf("CreateGroupResponse = %+v, want ids and epoch 1", created)
	}

	phone, complete := h.pair(t, laptop, "phone")
	if complete.GetGroupId() != created.GetGroupId() || complete.GetEpoch() != 1 {
		t.Fatalf("PairingComplete = %+v, want group %q at epoch 1", complete, created.GetGroupId())
	}
	if string(complete.GetWrappedGroupKey()) != "wrapped-for-phone" {
		t.Errorf("PairingComplete.WrappedGroupKey = %q, want the blob the inviter uploaded", complete.GetWrappedGroupKey())
	}

	ciphertext := []byte("encrypted clipboard content")
	laptop.send("put-1", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
		Epoch: 1,
		Size:  uint64(len(ciphertext)),
		Body:  &tppv1.EntryPutRequest_Ciphertext{Ciphertext: ciphertext},
	})
	var put tppv1.EntryPutResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_RESPONSE, &put)
	if !put.GetMeta().GetInline() || put.GetMeta().GetEpoch() != 1 {
		t.Errorf("EntryPutResponse.Meta = %+v, want an inline entry at epoch 1", put.GetMeta())
	}
	if got, want := put.GetMeta().GetExpiresAtUnixMs()-put.GetMeta().GetCreatedAtUnixMs(), (24 * time.Hour).Milliseconds(); got != want {
		t.Errorf("entry lifetime = %d ms, want %d ms exactly", got, want)
	}

	phone.send("latest-1", tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_REQUEST, &tppv1.EntryLatestRequest{})
	var latest tppv1.EntryLatestResponse
	phone.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_RESPONSE, &latest)
	if latest.GetMeta().GetEntryId() != put.GetMeta().GetEntryId() {
		t.Errorf("EntryLatestResponse.Meta.EntryId = %q, want %q", latest.GetMeta().GetEntryId(), put.GetMeta().GetEntryId())
	}
	if !bytes.Equal(latest.GetCiphertext(), ciphertext) {
		t.Errorf("EntryLatestResponse.Ciphertext = %q, want the bytes that were written", latest.GetCiphertext())
	}

	// The roster must be readable before anything may be revoked
	// (SPEC §3.3 steps 1-2).
	laptop.send("roster-1", tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_REQUEST, &tppv1.DeviceListRequest{})
	var roster tppv1.DeviceListResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_RESPONSE, &roster)
	if len(roster.GetDevices()) != 2 || roster.GetEpoch() != 1 {
		t.Fatalf("DeviceListResponse = %+v, want two devices at epoch 1", &roster)
	}
	for _, d := range roster.GetDevices() {
		if d.GetName() == "" {
			t.Error("DeviceListResponse carries a device with no name; the revocation dialog lists devices by name")
		}
	}

	laptop.send("rekey-1", tppv1.MessageType_MESSAGE_TYPE_REKEY_REQUEST, &tppv1.RekeyRequest{
		RevokedDeviceId: complete.GetDeviceId(),
		ExpectedEpoch:   1,
		WrappedKeys: []*tppv1.WrappedKey{
			{DeviceId: created.GetDeviceId(), WrappedGroupKey: []byte("wrapped-laptop-epoch2")},
		},
		StoreLink: testStoreLink,
	})

	var rekey tppv1.RekeyResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_REKEY_RESPONSE, &rekey)
	if rekey.GetEpoch() != 2 {
		t.Errorf("RekeyResponse.Epoch = %d, want 2", rekey.GetEpoch())
	}

	var epochChanged tppv1.EpochChanged
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_EPOCH_CHANGED, &epochChanged)
	if epochChanged.GetEpoch() != 2 || epochChanged.GetRevokedDeviceId() != complete.GetDeviceId() {
		t.Errorf("EpochChanged = %+v, want epoch 2 naming the revoked device", &epochChanged)
	}

	var newKey tppv1.WrappedKeyAvailable
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_WRAPPED_KEY_AVAILABLE, &newKey)
	if newKey.GetEpoch() != 2 || string(newKey.GetWrappedGroupKey()) != "wrapped-laptop-epoch2" {
		t.Errorf("WrappedKeyAvailable = {epoch %d}, want epoch 2 with the key the revoker uploaded", newKey.GetEpoch())
	}

	// SPEC §3.3 step 5: the socket goes down and the credential with it.
	if err := phone.awaitClose(); err == nil {
		t.Error("revoked device's connection stayed open, want it closed")
	}
	if _, _, err := websocket.Dial(context.Background(), h.url+"?device_id="+complete.GetDeviceId(), nil); err == nil {
		t.Error("revoked device could reconnect, want its credential invalidated")
	}

	// Entries written under the old epoch are not deleted; they expire
	// naturally (SPEC §3.3). The group simply refuses new ones at that epoch.
	laptop.send("put-stale", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
		Epoch: 1,
		Size:  uint64(len(ciphertext)),
		Body:  &tppv1.EntryPutRequest_Ciphertext{Ciphertext: ciphertext},
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_EPOCH_CONFLICT {
		t.Errorf("put at a stale epoch = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_EPOCH_CONFLICT)
	}
}

func TestUnauthenticatedConnectionIsLimited(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	c := h.dial(t, "")

	// Everything but group creation, pairing-join, offer minting and Hello
	// needs an identity. Accepting an offer is on this list deliberately: it hands over
	// the group key, so it is the one half of the joiner-emitted flow that a
	// connection with nothing to prove may not send.
	for _, typ := range []tppv1.MessageType{
		tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_REQUEST,
		tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_REQUEST,
		tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_REQUEST,
		tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_ACCEPT_REQUEST,
		tppv1.MessageType_MESSAGE_TYPE_REKEY_REQUEST,
	} {
		c.send("unauth", typ, &tppv1.DeviceListRequest{})
		if got := c.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED {
			t.Errorf("%s on an unauthenticated connection = %s, want %s", typ, got.GetCode(), tppv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED)
		}
	}
}

func TestUnknownDeviceCannotConnect(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	_, resp, err := websocket.Dial(context.Background(), h.url+"?device_id=not-a-device", nil)
	if err == nil {
		t.Fatal("dial with an unknown device id succeeded, want it refused")
	}
	if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusUnauthorized)
	}
}

func TestTokenIsConsumedExactlyOnce(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	token := h.token(t)

	first := h.dial(t, "")
	first.send("create", tppv1.MessageType_MESSAGE_TYPE_CREATE_GROUP_REQUEST, &tppv1.CreateGroupRequest{
		Token: token, DevicePublicKey: []byte("pk"), WrappedGroupKey: []byte("wrapped"), DeviceName: "one",
	})
	first.await(tppv1.MessageType_MESSAGE_TYPE_CREATE_GROUP_RESPONSE, nil)

	second := h.dial(t, "")
	second.send("create", tppv1.MessageType_MESSAGE_TYPE_CREATE_GROUP_REQUEST, &tppv1.CreateGroupRequest{
		Token: token, DevicePublicKey: []byte("pk"), WrappedGroupKey: []byte("wrapped"), DeviceName: "two",
	})
	if got := second.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED {
		t.Errorf("second CreateGroupRequest = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED)
	}

	third := h.dial(t, "")
	third.send("create", tppv1.MessageType_MESSAGE_TYPE_CREATE_GROUP_REQUEST, &tppv1.CreateGroupRequest{
		Token: "no-such-token", DevicePublicKey: []byte("pk"), WrappedGroupKey: []byte("wrapped"),
	})
	if got := third.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_NOT_FOUND {
		t.Errorf("CreateGroupRequest with an unknown token = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_NOT_FOUND)
	}
}

// TestJoinWaitsForAnOfflineInviter: a phone drops its socket the moment its
// app leaves the screen, which is exactly when its user carries the code to
// another device. The join is held, not failed, and reaches the inviter when
// it connects again (SPEC §3.2 step 3).
func TestJoinWaitsForAnOfflineInviter(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	phone, created := h.createGroup(t, "phone")
	phone.send("pair-start", tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_REQUEST, &tppv1.PairingStartRequest{})
	var start tppv1.PairingStartResponse
	phone.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_RESPONSE, &start)

	if err := phone.sock.Close(websocket.StatusNormalClosure, "app left the screen"); err != nil {
		t.Fatalf("closing the phone's socket: %v", err)
	}
	waitFor(t, func() bool { return !h.server.OnlineDevices(created.GetGroupId())[created.GetDeviceId()] })

	desktop := h.dial(t, "")
	desktop.send("join", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REQUEST, &tppv1.PairingJoinRequest{
		PairingToken: start.GetPairingToken(), DeviceName: "desktop", DevicePublicKey: []byte("pk-desktop"),
	})

	back := h.dial(t, created.GetDeviceId())
	var notice tppv1.PairingJoinNotice
	back.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_NOTICE, &notice)
	if notice.GetPairingToken() != start.GetPairingToken() || notice.GetDeviceName() != "desktop" ||
		string(notice.GetDevicePublicKey()) != "pk-desktop" {
		t.Fatalf("held PairingJoinNotice = %+v, want the desktop's join", &notice)
	}

	back.send("pair-key", tppv1.MessageType_MESSAGE_TYPE_PAIRING_WRAPPED_KEY_UPLOAD, &tppv1.PairingWrappedKeyUpload{
		PairingToken: start.GetPairingToken(), DeviceId: notice.GetDeviceId(), WrappedGroupKey: []byte("wrapped"),
	})
	back.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, nil)

	var complete tppv1.PairingComplete
	desktop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, &complete)
	if complete.GetDeviceId() != notice.GetDeviceId() || string(complete.GetWrappedGroupKey()) != "wrapped" {
		t.Errorf("PairingComplete = %+v, want the key for the desktop", &complete)
	}
}

// TestTurnedDownJoin: an inviter that turns a join down tells the relay, which
// deletes the joiner's device record and tells the joiner (SPEC §3.2 step 4).
func TestTurnedDownJoin(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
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

	laptop.send("reject-wrong", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REJECT, &tppv1.PairingJoinReject{
		PairingToken: start.GetPairingToken(), DeviceId: "someone-else",
	})
	if got := laptop.awaitError().GetCode(); got != tppv1.ErrorCode_ERROR_CODE_NOT_FOUND {
		t.Errorf("rejecting a device that did not join = %s, want %s", got, tppv1.ErrorCode_ERROR_CODE_NOT_FOUND)
	}

	laptop.send("reject", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REJECT, &tppv1.PairingJoinReject{
		PairingToken: start.GetPairingToken(), DeviceId: notice.GetDeviceId(),
	})
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REJECT, nil)
	if got := joiner.awaitError().GetCode(); got != tppv1.ErrorCode_ERROR_CODE_JOIN_REJECTED {
		t.Errorf("the joiner was told %s, want %s", got, tppv1.ErrorCode_ERROR_CODE_JOIN_REJECTED)
	}

	laptop.send("roster", tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_REQUEST, &tppv1.DeviceListRequest{})
	var roster tppv1.DeviceListResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_RESPONSE, &roster)
	if len(roster.GetDevices()) != 1 {
		t.Errorf("roster has %d devices, want 1: a turned-down join must leave nothing behind", len(roster.GetDevices()))
	}

	laptop.send("reject-again", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REJECT, &tppv1.PairingJoinReject{
		PairingToken: start.GetPairingToken(), DeviceId: notice.GetDeviceId(),
	})
	if got := laptop.awaitError().GetCode(); got != tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED {
		t.Errorf("rejecting a finished pairing = %s, want %s", got, tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED)
	}
}

// TestAbandonedJoinLeavesNothing: a joining device that goes away before it
// gets the key (the user cancelled) leaves no device record, and an inviter
// that confirms afterwards is told the code is gone rather than handing the
// key to nobody.
func TestAbandonedJoinLeavesNothing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, created := h.createGroup(t, "laptop")
	laptop.send("pair-start", tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_REQUEST, &tppv1.PairingStartRequest{})
	var start tppv1.PairingStartResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_RESPONSE, &start)

	joiner := h.dial(t, "")
	joiner.send("join", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REQUEST, &tppv1.PairingJoinRequest{
		PairingToken: start.GetPairingToken(), DeviceName: "desktop", DevicePublicKey: []byte("pk"),
	})
	var notice tppv1.PairingJoinNotice
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_NOTICE, &notice)

	if err := joiner.sock.Close(websocket.StatusNormalClosure, "cancelled"); err != nil {
		t.Fatalf("closing the joiner's socket: %v", err)
	}
	waitFor(t, func() bool {
		devices, err := h.store.ListDevices(context.Background(), created.GetGroupId())
		return err == nil && len(devices) == 1
	})

	laptop.send("pair-key", tppv1.MessageType_MESSAGE_TYPE_PAIRING_WRAPPED_KEY_UPLOAD, &tppv1.PairingWrappedKeyUpload{
		PairingToken: start.GetPairingToken(), DeviceId: notice.GetDeviceId(), WrappedGroupKey: []byte("wrapped"),
	})
	if got := laptop.awaitError().GetCode(); got != tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED {
		t.Errorf("confirming an abandoned join = %s, want %s", got, tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED)
	}
}

func TestPairingTokenIsSingleUse(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, _ := h.createGroup(t, "laptop")

	laptop.send("pair-start", tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_REQUEST, &tppv1.PairingStartRequest{})
	var start tppv1.PairingStartResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_RESPONSE, &start)

	join := func(c *client) {
		c.send("join", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REQUEST, &tppv1.PairingJoinRequest{
			PairingToken: start.GetPairingToken(), DeviceName: "joiner", DevicePublicKey: []byte("pk"),
		})
	}

	first := h.dial(t, "")
	join(first)
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_NOTICE, nil)

	second := h.dial(t, "")
	join(second)
	if got := second.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED {
		t.Errorf("second join = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED)
	}

	// The losing joiner must not have been left in the group.
	laptop.send("roster", tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_REQUEST, &tppv1.DeviceListRequest{})
	var roster tppv1.DeviceListResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_RESPONSE, &roster)
	if len(roster.GetDevices()) != 2 {
		t.Errorf("roster has %d devices, want 2: a rejected join must leave nothing behind", len(roster.GetDevices()))
	}

	unknown := h.dial(t, "")
	unknown.send("join", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REQUEST, &tppv1.PairingJoinRequest{
		PairingToken: "no-such-pairing", DeviceName: "x", DevicePublicKey: []byte("pk"),
	})
	if got := unknown.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED {
		t.Errorf("join with an unknown token = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED)
	}
}

func TestEntrySizePaths(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, _ := h.createGroup(t, "laptop")

	tests := []struct {
		name       string
		size       int
		wantInline bool
	}{
		{name: "inline", size: testInlineMax, wantInline: true},
		{name: "blob backend", size: testInlineMax + 1, wantInline: false},
		{name: "at the frame cap", size: testFrameMax, wantInline: false},
	}

	for _, tt := range tests {
		body := bytes.Repeat([]byte("c"), tt.size)
		laptop.send("put-"+tt.name, tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
			Epoch: 1, Size: uint64(tt.size),
			Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: body},
		})
		var put tppv1.EntryPutResponse
		laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_RESPONSE, &put)
		if put.GetMeta().GetInline() != tt.wantInline {
			t.Errorf("%s: EntryPutResponse.Meta.Inline = %v, want %v", tt.name, put.GetMeta().GetInline(), tt.wantInline)
		}

		// Whatever the storage, a fetch returns the ciphertext: where an entry
		// lives is the server's problem, not the client's.
		laptop.send("fetch-"+tt.name, tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_REQUEST, &tppv1.EntryFetchRequest{
			EntryId: put.GetMeta().GetEntryId(),
		})
		var fetched tppv1.EntryFetchResponse
		laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_RESPONSE, &fetched)
		if !bytes.Equal(fetched.GetCiphertext(), body) {
			t.Errorf("%s: fetched %d bytes, want %d", tt.name, len(fetched.GetCiphertext()), len(body))
		}

		// A non-inline latest carries metadata only (SPEC §4.3).
		laptop.send("latest-"+tt.name, tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_REQUEST, &tppv1.EntryLatestRequest{})
		var latest tppv1.EntryLatestResponse
		laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_RESPONSE, &latest)
		if got := len(latest.GetCiphertext()) > 0; got != tt.wantInline {
			t.Errorf("%s: EntryLatestResponse carried a body = %v, want %v", tt.name, got, tt.wantInline)
		}
	}

	laptop.send("put-oversize", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
		Epoch: 1, Size: testMaxBytes + 1,
		Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: bytes.Repeat([]byte("c"), testMaxBytes+1)},
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_TOO_LARGE {
		t.Errorf("oversize put = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_TOO_LARGE)
	}

	// Above one frame but under the entry cap: the chunked path's job.
	laptop.send("put-over-frame", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
		Epoch: 1, Size: testFrameMax + 1,
		Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: bytes.Repeat([]byte("c"), testFrameMax+1)},
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_TOO_LARGE || !strings.Contains(got.GetMessage(), "in chunks") {
		t.Errorf("put over one frame = %s %q, want %s naming the chunked path", got.GetCode(), got.GetMessage(), tppv1.ErrorCode_ERROR_CODE_TOO_LARGE)
	}

	laptop.send("put-handle", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
		Epoch: 1, Size: 10,
		Body: &tppv1.EntryPutRequest_UploadHandle{UploadHandle: "no-such-upload"},
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_NOT_FOUND {
		t.Errorf("put with an unknown upload handle = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_NOT_FOUND)
	}
}

// TestEntryEviction: when the storage limit needs room, the oldest entry goes,
// every device of the group — the writer too — hears about it, and a fetch of
// it answers NOT_FOUND.
func TestEntryEviction(t *testing.T) {
	t.Parallel()

	const size = testInlineMax + 100
	h := newHarnessWithQuota(t, ws.Options{Logger: slog.New(slog.DiscardHandler)},
		quota.NewMemory(quota.Options{Limits: quota.Limits{GroupBytes: 2 * size}}))
	laptop, _ := h.createGroup(t, "laptop")
	phone, _ := h.pair(t, laptop, "phone")

	put := func(id string) {
		t.Helper()
		laptop.send("put-"+id, tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
			EntryId: id, Epoch: 1, Size: size,
			Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: bytes.Repeat([]byte("c"), size)},
		})
		laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_RESPONSE, &tppv1.EntryPutResponse{})
	}
	put("first")
	put("second")
	put("third")

	for name, c := range map[string]*client{"writer": laptop, "peer": phone} {
		var ev tppv1.EntryEvicted
		c.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_EVICTED, &ev)
		if ev.GetEntryId() != "first" {
			t.Errorf("%s: EntryEvicted.EntryId = %q, want %q", name, ev.GetEntryId(), "first")
		}
	}

	phone.send("fetch", tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_REQUEST, &tppv1.EntryFetchRequest{EntryId: "first"})
	if got := phone.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_NOT_FOUND {
		t.Errorf("fetch of an evicted entry = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_NOT_FOUND)
	}
}

// TestEntryQuotaErrors: an entry bigger than the storage limit is TOO_LARGE;
// one that would fit but cannot, because uploads in flight hold the room, is
// QUOTA_EXCEEDED.
func TestEntryQuotaErrors(t *testing.T) {
	t.Parallel()

	ledger := quota.NewMemory(quota.Options{Limits: quota.Limits{TotalBytes: 3 * testInlineMax}})
	h := newHarnessWithQuota(t, ws.Options{Logger: slog.New(slog.DiscardHandler)}, ledger)
	laptop, _ := h.createGroup(t, "laptop")

	put := func(size int) *tppv1.Error {
		laptop.send("put", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
			Epoch: 1, Size: uint64(size),
			Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: bytes.Repeat([]byte("c"), size)},
		})
		return laptop.awaitError()
	}

	if got := put(3*testInlineMax + 1); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_TOO_LARGE {
		t.Errorf("put over the storage limit = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_TOO_LARGE)
	}

	if _, err := ledger.Reserve(context.Background(), quota.Reservation{
		EntryID: "inflight", GroupID: "elsewhere", Size: 2 * testInlineMax, ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	if got := put(testInlineMax + 2); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_QUOTA_EXCEEDED {
		t.Errorf("put with the room held = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_QUOTA_EXCEEDED)
	}
}

// TestEntryIDIsChosenByTheClient covers the wire half of /spec/crypto.md §5.3:
// the writer picks the id it binds into its ciphertext, the server files the
// entry under exactly that id, and it refuses one that is already taken rather
// than overwriting anything.
func TestEntryIDIsChosenByTheClient(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, _ := h.createGroup(t, "laptop")
	body := []byte("ciphertext")

	const chosen = "client-chosen-id_0"
	laptop.send("put-chosen", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
		EntryId: chosen, Epoch: 1, Size: uint64(len(body)),
		Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: body},
	})
	var put tppv1.EntryPutResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_RESPONSE, &put)
	if got := put.GetMeta().GetEntryId(); got != chosen {
		t.Fatalf("EntryPutResponse.Meta.EntryId = %q, want the client's %q", got, chosen)
	}

	// A second write under the same id is refused; the first entry stands.
	laptop.send("put-duplicate", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
		EntryId: chosen, Epoch: 1, Size: 5,
		Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: []byte("other")},
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
		t.Errorf("duplicate entry id = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
	}
	laptop.send("fetch-chosen", tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_REQUEST, &tppv1.EntryFetchRequest{EntryId: chosen})
	var fetched tppv1.EntryFetchResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_RESPONSE, &fetched)
	if !bytes.Equal(fetched.GetCiphertext(), body) {
		t.Error("the duplicate write replaced the original ciphertext")
	}

	// An id that is not a usable key or filename never reaches storage.
	for _, bad := range []string{"../escape", "a/b", "has space"} {
		laptop.send("put-bad", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
			EntryId: bad, Epoch: 1, Size: uint64(len(body)),
			Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: body},
		})
		if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
			t.Errorf("entry id %q = %s, want %s", bad, got.GetCode(), tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
		}
	}

	// An empty id still works: the server assigns one for a client that binds
	// none, and says which.
	laptop.send("put-empty", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
		Epoch: 1, Size: uint64(len(body)),
		Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: body},
	})
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_RESPONSE, &put)
	if put.GetMeta().GetEntryId() == "" {
		t.Error("the server assigned no entry id")
	}
}

func TestHistoryIsPulledNewestFirst(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, _ := h.createGroup(t, "laptop")

	var ids []string
	for i := range 3 {
		body := []byte{byte('a' + i)}
		laptop.send("put", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
			Epoch: 1, Size: 1, Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: body},
		})
		var put tppv1.EntryPutResponse
		laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_RESPONSE, &put)
		ids = append(ids, put.GetMeta().GetEntryId())
	}

	laptop.send("history", tppv1.MessageType_MESSAGE_TYPE_ENTRY_HISTORY_REQUEST, &tppv1.EntryHistoryRequest{Limit: 2})
	var page tppv1.EntryHistoryResponse
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_HISTORY_RESPONSE, &page)
	if len(page.GetEntries()) != 2 {
		t.Fatalf("history page has %d entries, want 2", len(page.GetEntries()))
	}
	if page.GetEntries()[0].GetEntryId() != ids[2] {
		t.Errorf("history[0] = %q, want the newest entry %q", page.GetEntries()[0].GetEntryId(), ids[2])
	}
	if page.GetNextBeforeUnixMs() == 0 {
		t.Error("history returned no cursor after a full page, want one to continue from")
	}
}

func TestUnsupportedAndMalformedFrames(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, _ := h.createGroup(t, "laptop")

	// A type the server does not handle is answered, not met with a closed
	// socket (SPEC §5.1).
	laptop.send("push-back", tppv1.MessageType_MESSAGE_TYPE_EPOCH_CHANGED, &tppv1.EpochChanged{Epoch: 9})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_UNSUPPORTED_MESSAGE {
		t.Errorf("event sent to the server = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_UNSUPPORTED_MESSAGE)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := laptop.sock.Write(ctx, websocket.MessageBinary, []byte{0xff, 0xff, 0xff}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
		t.Errorf("undecodable envelope = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
	}

	// The connection survives both: one bad frame is not a reason to hang up.
	laptop.send("roster", tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_REQUEST, &tppv1.DeviceListRequest{})
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_RESPONSE, nil)
}

func TestRekeyRejectsStaleEpochAndSelfRevocation(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, created := h.createGroup(t, "laptop")
	_, complete := h.pair(t, laptop, "phone")

	laptop.send("rekey-stale", tppv1.MessageType_MESSAGE_TYPE_REKEY_REQUEST, &tppv1.RekeyRequest{
		RevokedDeviceId: complete.GetDeviceId(),
		ExpectedEpoch:   7,
		WrappedKeys:     []*tppv1.WrappedKey{{DeviceId: created.GetDeviceId(), WrappedGroupKey: []byte("k")}},
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_EPOCH_CONFLICT {
		t.Errorf("rekey at a stale epoch = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_EPOCH_CONFLICT)
	}

	laptop.send("rekey-self", tppv1.MessageType_MESSAGE_TYPE_REKEY_REQUEST, &tppv1.RekeyRequest{
		RevokedDeviceId: created.GetDeviceId(),
		ExpectedEpoch:   1,
		WrappedKeys:     []*tppv1.WrappedKey{{DeviceId: complete.GetDeviceId(), WrappedGroupKey: []byte("k")}},
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
		t.Errorf("self-revocation = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
	}

	laptop.send("rekey-short", tppv1.MessageType_MESSAGE_TYPE_REKEY_REQUEST, &tppv1.RekeyRequest{
		RevokedDeviceId: complete.GetDeviceId(),
		ExpectedEpoch:   1,
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
		t.Errorf("rekey missing a remaining device's key = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
	}

	// None of the rejections may have moved the group.
	group, err := h.store.GetGroup(context.Background(), created.GetGroupId())
	if err != nil {
		t.Fatalf("GetGroup() error = %v", err)
	}
	if group.Epoch != 1 {
		t.Errorf("epoch after three rejected rekeys = %d, want 1", group.Epoch)
	}
}

// TestOfflineDeviceCollectsItsWrappedKeyOnConnect covers the half of SPEC §3.3
// that has no live socket: a device that missed the rekey must find its key
// waiting rather than be locked out.
func TestOfflineDeviceCollectsItsWrappedKeyOnConnect(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, created := h.createGroup(t, "laptop")
	phone, phoneComplete := h.pair(t, laptop, "phone")
	tablet, tabletComplete := h.pair(t, laptop, "tablet")

	// The tablet goes away before the revocation happens.
	if err := tablet.sock.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatalf("closing the tablet connection: %v", err)
	}

	laptop.send("rekey", tppv1.MessageType_MESSAGE_TYPE_REKEY_REQUEST, &tppv1.RekeyRequest{
		RevokedDeviceId: phoneComplete.GetDeviceId(),
		ExpectedEpoch:   1,
		WrappedKeys: []*tppv1.WrappedKey{
			{DeviceId: created.GetDeviceId(), WrappedGroupKey: []byte("laptop-e2")},
			{DeviceId: tabletComplete.GetDeviceId(), WrappedGroupKey: []byte("tablet-e2")},
		},
		StoreLink: testStoreLink,
	})
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_REKEY_RESPONSE, nil)
	if err := phone.awaitClose(); err == nil {
		t.Error("revoked device's connection stayed open, want it closed")
	}

	reconnected := h.dial(t, tabletComplete.GetDeviceId())
	var key tppv1.WrappedKeyAvailable
	reconnected.await(tppv1.MessageType_MESSAGE_TYPE_WRAPPED_KEY_AVAILABLE, &key)
	if key.GetEpoch() != 2 || string(key.GetWrappedGroupKey()) != "tablet-e2" {
		t.Errorf("WrappedKeyAvailable on connect = {epoch %d}, want epoch 2 with the tablet's key", key.GetEpoch())
	}
}

func TestSecondConnectionReplacesTheFirst(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, created := h.createGroup(t, "laptop")

	replacement := h.dial(t, created.GetDeviceId())
	if err := laptop.awaitClose(); err == nil {
		t.Error("the displaced connection stayed open, want it closed")
	}

	replacement.send("roster", tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_REQUEST, &tppv1.DeviceListRequest{})
	replacement.await(tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_RESPONSE, nil)
}

func TestGroupsAreIsolated(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	one, _ := h.createGroup(t, "one")
	two, _ := h.createGroup(t, "two")

	body := []byte("secret")
	one.send("put", tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST, &tppv1.EntryPutRequest{
		Epoch: 1, Size: uint64(len(body)), Body: &tppv1.EntryPutRequest_Ciphertext{Ciphertext: body},
	})
	var put tppv1.EntryPutResponse
	one.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_RESPONSE, &put)

	two.send("fetch", tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_REQUEST, &tppv1.EntryFetchRequest{
		EntryId: put.GetMeta().GetEntryId(),
	})
	if got := two.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_NOT_FOUND {
		t.Errorf("cross-group fetch = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_NOT_FOUND)
	}

	two.send("latest", tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_REQUEST, &tppv1.EntryLatestRequest{})
	var latest tppv1.EntryLatestResponse
	two.await(tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_RESPONSE, &latest)
	if latest.GetMeta() != nil {
		t.Error("a second group saw another group's entry as its latest")
	}
}

// offer runs the joiner-emitted flow of docs/internal/plans/joiner-emitted-pairing.md and
// returns the offering device's connection, the code it would display, and the
// completion it receives once the member accepts.
func (h *harness) offer(t *testing.T, name string) (*client, *tppv1.PairingOfferResponse) {
	t.Helper()

	joiner := h.dial(t, "")
	joiner.send("offer-1", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_REQUEST, &tppv1.PairingOfferRequest{
		DeviceName:      name,
		DevicePublicKey: []byte("pk-" + name),
	})
	var offered tppv1.PairingOfferResponse
	joiner.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_RESPONSE, &offered)
	if offered.GetOfferCode() == "" || offered.GetExpiresAtUnixMs() <= time.Now().UnixMilli() {
		t.Fatalf("PairingOfferResponse = %+v, want a code with a future expiry", &offered)
	}
	return joiner, &offered
}

// TestOfferPairsInTheJoinerEmittedDirection is the flow the member-emitted
// pairing above cannot express: the device with no group key mints the code,
// and a member admits it.
func TestOfferPairsInTheJoinerEmittedDirection(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, created := h.createGroup(t, "laptop")

	joiner, offered := h.offer(t, "phone")

	laptop.send("accept", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_ACCEPT_REQUEST, &tppv1.PairingOfferAcceptRequest{
		OfferCode:       offered.GetOfferCode(),
		DevicePublicKey: []byte("pk-phone"),
		WrappedGroupKey: []byte("wrapped-for-phone"),
	})

	// Both sides are told, and both are told the same thing: the member learns
	// the identifier of the device it admitted, and the joiner learns
	// everything it needs to become a member.
	var memberSaw, joinerSaw tppv1.PairingComplete
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, &memberSaw)
	joiner.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, &joinerSaw)

	if joinerSaw.GetGroupId() != created.GetGroupId() {
		t.Errorf("joiner's group = %q, want %q", joinerSaw.GetGroupId(), created.GetGroupId())
	}
	if joinerSaw.GetEpoch() != 1 {
		t.Errorf("joiner's epoch = %d, want 1", joinerSaw.GetEpoch())
	}
	if string(joinerSaw.GetWrappedGroupKey()) != "wrapped-for-phone" {
		t.Errorf("joiner's wrapped key = %q, want the member's own bytes relayed verbatim",
			joinerSaw.GetWrappedGroupKey())
	}
	if memberSaw.GetDeviceId() != joinerSaw.GetDeviceId() || joinerSaw.GetDeviceId() == "" {
		t.Errorf("device id: member saw %q, joiner saw %q; want one non-empty id",
			memberSaw.GetDeviceId(), joinerSaw.GetDeviceId())
	}

	// The admitted device is a member: it can dial with its new identity and
	// the group's roster names it.
	h.dial(t, joinerSaw.GetDeviceId())
	devices, err := h.store.ListDevices(context.Background(), created.GetGroupId())
	if err != nil {
		t.Fatalf("ListDevices() error = %v", err)
	}
	if len(devices) != 2 {
		t.Fatalf("group has %d devices, want 2", len(devices))
	}
	if devices[1].Name != "phone" || string(devices[1].PublicKey) != "pk-phone" {
		t.Errorf("admitted device = %+v, want the offered name and key", devices[1])
	}
}

// TestOfferAdmitsExactlyOneDevice covers both ways a second accept can arrive:
// a member retrying, and two members racing. Either way the group gains one
// device, never two.
func TestOfferAdmitsExactlyOneDevice(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, created := h.createGroup(t, "laptop")
	desktop, _ := h.pair(t, laptop, "desktop")

	joiner, offered := h.offer(t, "phone")
	accept := &tppv1.PairingOfferAcceptRequest{
		OfferCode:       offered.GetOfferCode(),
		DevicePublicKey: []byte("pk-phone"),
		WrappedGroupKey: []byte("wrapped-for-phone"),
	}

	laptop.send("accept", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_ACCEPT_REQUEST, accept)
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, nil)
	joiner.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, nil)

	// The second member holds the same code — it could have scanned the same
	// screen — and is refused rather than admitting the device a second time.
	desktop.send("accept", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_ACCEPT_REQUEST, accept)
	if got := desktop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED {
		t.Errorf("second accept = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED)
	}

	devices, err := h.store.ListDevices(context.Background(), created.GetGroupId())
	if err != nil {
		t.Fatalf("ListDevices() error = %v", err)
	}
	if len(devices) != 3 {
		t.Fatalf("group has %d devices, want 3 (laptop, desktop and one phone)", len(devices))
	}
}

// TestOfferRefusesASubstitutedPublicKey is the check that keeps the relay out
// of the trust path: the member must wrap to the key the offer was minted
// with, byte for byte, or the accept does not complete.
func TestOfferRefusesASubstitutedPublicKey(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, created := h.createGroup(t, "laptop")
	_, offered := h.offer(t, "phone")

	laptop.send("accept", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_ACCEPT_REQUEST, &tppv1.PairingOfferAcceptRequest{
		OfferCode:       offered.GetOfferCode(),
		DevicePublicKey: []byte("pk-phone-but-not-quite"),
		WrappedGroupKey: []byte("wrapped-for-somebody-else"),
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
		t.Errorf("accept with a substituted key = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
	}

	devices, err := h.store.ListDevices(context.Background(), created.GetGroupId())
	if err != nil {
		t.Fatalf("ListDevices() error = %v", err)
	}
	if len(devices) != 1 {
		t.Errorf("group has %d devices, want 1: a refused accept admits nobody", len(devices))
	}

	// And the offer survives: a mismatch is the member's mistake, not the
	// offering device's, so the code it is showing still works.
	if _, err := h.store.GetOffer(context.Background(), offered.GetOfferCode()); err != nil {
		t.Errorf("GetOffer() after a refused accept = %v, want the offer still live", err)
	}
}

// TestExpiredOfferIsRefused proves the TTL is load-bearing rather than
// decorative, and that the joiner is told why.
func TestExpiredOfferIsRefused(t *testing.T) {
	t.Parallel()

	// A TTL that has already passed by the time the accept arrives.
	h := newHarnessWithOptions(t, ws.Options{
		Logger:     slog.New(slog.DiscardHandler),
		PairingTTL: time.Nanosecond,
	})
	laptop, _ := h.createGroup(t, "laptop")

	joiner := h.dial(t, "")
	joiner.send("offer", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_REQUEST, &tppv1.PairingOfferRequest{
		DeviceName:      "phone",
		DevicePublicKey: []byte("pk-phone"),
	})
	var offered tppv1.PairingOfferResponse
	joiner.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_RESPONSE, &offered)

	laptop.send("accept", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_ACCEPT_REQUEST, &tppv1.PairingOfferAcceptRequest{
		OfferCode:       offered.GetOfferCode(),
		DevicePublicKey: []byte("pk-phone"),
		WrappedGroupKey: []byte("wrapped-for-phone"),
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED {
		t.Errorf("accept of an expired offer = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED)
	}
}

// TestOfferRequiresTheOfferingDeviceToBeConnected covers the one rollback in
// this flow: a joiner that has gone away holds neither an identity nor a key,
// so a device admitted for it could never read anything.
func TestOfferRequiresTheOfferingDeviceToBeConnected(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	laptop, created := h.createGroup(t, "laptop")

	joiner, offered := h.offer(t, "phone")
	_ = joiner.sock.CloseNow()
	// Wait for the fact this test turns on: that the server has noticed the
	// close and dropped its route to the offering device. The device count was
	// the wrong thing to watch — an offering device is not a member, so the
	// group already had its one device before the socket closed, and the wait
	// returned having observed nothing. The accept then raced the server's
	// unregister, and when it won, the server admitted the device and replied
	// PAIRING_COMPLETE instead of taking the rollback path below.
	waitFor(t, func() bool { return h.server.WaitingOffers() == 0 })

	laptop.send("accept", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_ACCEPT_REQUEST, &tppv1.PairingOfferAcceptRequest{
		OfferCode:       offered.GetOfferCode(),
		DevicePublicKey: []byte("pk-phone"),
		WrappedGroupKey: []byte("wrapped-for-phone"),
	})
	if got := laptop.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_NOT_FOUND {
		t.Fatalf("accept for a departed joiner = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_NOT_FOUND)
	}

	devices, err := h.store.ListDevices(context.Background(), created.GetGroupId())
	if err != nil {
		t.Fatalf("ListDevices() error = %v", err)
	}
	if len(devices) != 1 {
		t.Errorf("group has %d devices, want 1: the admission is rolled back", len(devices))
	}
}

// TestOfferMintingIsRateLimited bounds the one frame this server answers for a
// caller that has proved nothing at all.
func TestOfferMintingIsRateLimited(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	c := h.dial(t, "")

	for i := range ws.OffersPerConn {
		c.send("offer", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_REQUEST, &tppv1.PairingOfferRequest{
			DeviceName:      "phone",
			DevicePublicKey: []byte("pk-phone"),
		})
		var offered tppv1.PairingOfferResponse
		c.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_RESPONSE, &offered)
		if offered.GetOfferCode() == "" {
			t.Fatalf("offer %d returned no code", i)
		}
	}

	c.send("offer", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_REQUEST, &tppv1.PairingOfferRequest{
		DeviceName:      "phone",
		DevicePublicKey: []byte("pk-phone"),
	})
	if got := c.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_RATE_LIMITED {
		t.Errorf("offer %d = %s, want %s", ws.OffersPerConn+1, got.GetCode(), tppv1.ErrorCode_ERROR_CODE_RATE_LIMITED)
	}
}

// TestOfferRejectsAKeylessRequest: without a public key there is nothing for a
// member to wrap to, so the offer is refused rather than stored half-formed.
func TestOfferRejectsAKeylessRequest(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	c := h.dial(t, "")
	c.send("offer", tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_REQUEST, &tppv1.PairingOfferRequest{DeviceName: "phone"})
	if got := c.awaitError(); got.GetCode() != tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
		t.Errorf("offer with no public key = %s, want %s", got.GetCode(), tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
	}
}

// TestInviterMayReplyBeforeTheJoinerFinishesJoining pins the ordering inside
// handlePairingJoin: the joiner must be routable before the inviter is told it
// exists. The hook runs on the joiner's own goroutine at the moment the notice
// has been queued, so the inviter's upload is handled while the join handler is
// still mid-flight — the window that, when the registration came last, dropped
// PairingComplete on the floor.
func TestInviterMayReplyBeforeTheJoinerFinishesJoining(t *testing.T) {
	h := newHarness(t)
	inviter, _ := h.createGroup(t, "inviter")

	inviter.send("pair-start", tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_REQUEST, &tppv1.PairingStartRequest{})
	var start tppv1.PairingStartResponse
	inviter.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_RESPONSE, &start)

	replied := make(chan struct{})
	h.server.SetAfterPairingNotice(func() {
		// Waiting for the inviter's own acknowledgement is what makes this
		// deterministic: it is only produced after the server has tried to
		// push the joiner's copy, so the attempt has provably happened by the
		// time the join handler resumes.
		var notice tppv1.PairingJoinNotice
		inviter.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_NOTICE, &notice)
		inviter.send("pair-key", tppv1.MessageType_MESSAGE_TYPE_PAIRING_WRAPPED_KEY_UPLOAD, &tppv1.PairingWrappedKeyUpload{
			PairingToken:    start.GetPairingToken(),
			DeviceId:        notice.GetDeviceId(),
			WrappedGroupKey: []byte("wrapped-for-joiner"),
		})
		inviter.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, nil)
		close(replied)
	})

	joiner := h.dial(t, "")
	joiner.send("pair-join", tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REQUEST, &tppv1.PairingJoinRequest{
		PairingToken:    start.GetPairingToken(),
		DeviceName:      "joiner",
		DevicePublicKey: []byte("pk-joiner"),
	})
	<-replied

	var complete tppv1.PairingComplete
	joiner.await(tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, &complete)
	if string(complete.GetWrappedGroupKey()) != "wrapped-for-joiner" {
		t.Fatalf("PairingComplete = %+v, want the key the inviter wrapped", &complete)
	}
}

func TestIdleConnectionsArePinged(t *testing.T) {
	t.Parallel()

	const interval = 20 * time.Millisecond
	h := newHarnessWithOptions(t, ws.Options{
		Logger:       slog.New(slog.DiscardHandler),
		PingInterval: interval,
	})

	// A peer that answers pings survives any amount of silence: this is the
	// clipboard socket between two copies.
	laptop, created := h.createGroup(t, "laptop")
	time.Sleep(20 * interval)
	laptop.send("roster", tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_REQUEST, &tppv1.DeviceListRequest{})
	laptop.await(tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_RESPONSE, nil)

	// A peer that does not is gone, whatever TCP says. Nothing reads this
	// socket, so nothing answers the server's pings.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	silent, _, err := websocket.Dial(ctx, h.url+"?device_id="+created.GetDeviceId(), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = silent.CloseNow() })
	time.Sleep(20 * interval)

	readCtx, readCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer readCancel()
	// Whatever the server queued before giving up is still in the buffer; the
	// close is what comes after it.
	for err == nil {
		_, _, err = silent.Read(readCtx)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("read on an unresponsive peer: %v, want the server to have closed it", err)
	}
}

// TestBusyConnectionsAreNotDroppedForALatePong is the phone uploading a large
// chunk over a slow link: its WebSocket writes the message whole, so it cannot
// answer a ping until the message is out, which takes longer than the ping
// interval. The connection must survive that, and every request on it with it.
func TestBusyConnectionsAreNotDroppedForALatePong(t *testing.T) {
	t.Parallel()

	const interval = 20 * time.Millisecond
	h := newHarnessWithOptions(t, ws.Options{
		Logger:       slog.New(slog.DiscardHandler),
		PingInterval: interval,
	})
	_, created := h.createGroup(t, "laptop")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	phone, _, err := websocket.Dial(ctx, h.url+"?device_id="+created.GetDeviceId(), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = phone.CloseNow() })

	// Nothing reads this socket while the frame goes out, so no ping is
	// answered: the pong is behind the message, as it is on the phone. The
	// frame trickles out over many ping intervals.
	w, err := phone.Writer(ctx, websocket.MessageBinary)
	if err != nil {
		t.Fatalf("writer: %v", err)
	}
	piece := make([]byte, 2<<10) // 32 KiB in all, under the harness's frame limit
	for i := 0; i < 16; i++ {
		if _, err := w.Write(piece); err != nil {
			t.Fatalf("write piece %d: %v, want the server to keep a busy connection", i, err)
		}
		// Pacing the upload, not waiting for a condition: this is the slow link.
		time.Sleep(interval / 2)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("finish the frame: %v", err)
	}

	// The frame is no envelope, so the server answers with an error — which
	// it can only do on a connection it kept.
	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	for {
		_, data, err := phone.Read(readCtx)
		if err != nil {
			t.Fatalf("read after a slow frame: %v, want the server's answer on the same connection", err)
		}
		var env tppv1.Envelope
		if proto.Unmarshal(data, &env) == nil && env.GetType() == tppv1.MessageType_MESSAGE_TYPE_ERROR {
			return
		}
	}
}
