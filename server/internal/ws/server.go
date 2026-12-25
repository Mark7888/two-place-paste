package ws

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
	"github.com/Mark7888/two-place-paste/server/internal/store"
)

// DefaultPath is where the transport is mounted.
const DefaultPath = "/ws"

// Defaults for the tunables below.
const (
	defaultPairingTTL   = 5 * time.Minute // SPEC §3.2
	defaultHistoryLimit = 50
	maxHistoryLimit     = 200

	// frameOverhead is the slack allowed above the ciphertext cap for envelope
	// and protobuf framing. The sum is the socket's read limit, which is what
	// enforces the cap at the reader rather than after buffering (SPEC §4.3).
	frameOverhead = 64 << 10
)

// Options configures a Server. The zero value is usable.
type Options struct {
	// Logger receives connection-scoped logs. Defaults to slog.Default().
	Logger *slog.Logger

	// Path is the WebSocket endpoint. Defaults to DefaultPath.
	Path string

	// PairingTTL is how long a pairing token lives. Defaults to 5 minutes
	// (SPEC §3.2).
	PairingTTL time.Duration

	// DefaultHistoryLimit is the page size for a history request that does not
	// ask for one; MaxHistoryLimit caps what it may ask for.
	DefaultHistoryLimit int
	MaxHistoryLimit     int

	// OriginPatterns are the browser origins allowed to open a socket. Empty
	// means same-origin only, which is what a self-hosted deployment wants:
	// the desktop and mobile clients are not browsers and send no Origin.
	OriginPatterns []string

	// PingInterval is how often an idle connection is pinged to keep proxies
	// and NATs from dropping it. Defaults to 25 seconds; tests shorten it.
	PingInterval time.Duration

	// Now supplies UTC timestamps; tests replace it.
	Now func() time.Time

	// Items is the store (SPEC §4.6). Without it every store request is
	// answered as unknown, as by a relay that predates the store.
	Items StoreItems

	// OperatorURL is the relay operator's website, sent to every group in
	// GroupInfoResponse (SPEC §4.4). Empty sends none.
	OperatorURL string

	// Metrics is told about connections, requests and pairings
	// (SPEC §4.7). Nil reports nothing.
	Metrics Metrics
}

// Server is the WebSocket transport and its protocol handlers.
type Server struct {
	store   Store
	entries Entries
	items   StoreItems
	hub     *Hub
	logger  *slog.Logger

	path                string
	pairingTTL          time.Duration
	defaultHistoryLimit int
	maxHistoryLimit     int
	originPatterns      []string
	pingInterval        time.Duration
	now                 func() time.Time
	operatorURL         string
	metrics             Metrics

	// sockets counts open WebSockets, authenticated or not; the hub only
	// knows the authenticated ones.
	sockets atomic.Int64

	// protocolMin is ProtocolMin. It is a field only so tests can raise it
	// while connections are being served: there is no setting to change it
	// (SPEC §5.3).
	protocolMin atomic.Uint32

	// afterPairingNotice runs once the join notice has been queued for the
	// inviter. Only tests set it, to drive the inviter's reply at the exact
	// point where the joiner used to be unroutable.
	afterPairingNotice func()
}

// New returns a Server over the given store and entry service.
func New(st Store, en Entries, opts Options) *Server {
	s := &Server{
		store:               st,
		entries:             en,
		items:               opts.Items,
		hub:                 NewHub(),
		logger:              opts.Logger,
		path:                opts.Path,
		pairingTTL:          opts.PairingTTL,
		defaultHistoryLimit: opts.DefaultHistoryLimit,
		maxHistoryLimit:     opts.MaxHistoryLimit,
		originPatterns:      opts.OriginPatterns,
		pingInterval:        opts.PingInterval,
		now:                 opts.Now,
		operatorURL:         opts.OperatorURL,
		metrics:             opts.Metrics,
	}
	s.protocolMin.Store(ProtocolMin)
	if s.metrics == nil {
		s.metrics = noMetrics{}
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.path == "" {
		s.path = DefaultPath
	}
	if s.pairingTTL <= 0 {
		s.pairingTTL = defaultPairingTTL
	}
	if s.defaultHistoryLimit <= 0 {
		s.defaultHistoryLimit = defaultHistoryLimit
	}
	if s.maxHistoryLimit <= 0 {
		s.maxHistoryLimit = maxHistoryLimit
	}
	if s.pingInterval <= 0 {
		s.pingInterval = pingInterval
	}
	if s.now == nil {
		s.now = func() time.Time { return time.Now().UTC() }
	}
	return s
}

// ServeHTTP upgrades the request and serves the connection until it closes.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	level, err := protocolLevel(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// Before the device lookup: an app too old to speak to this relay is
	// told so whatever its record says, and it costs the store nothing.
	if level < s.protocolMin.Load() {
		s.refuseOutdated(w)
		return
	}

	// Identity is established before the upgrade, so an unknown device never
	// gets a socket at all.
	var device store.Device
	if deviceID := r.URL.Query().Get("device_id"); deviceID != "" {
		device, err = s.store.GetDevice(ctx, deviceID)
		if errors.Is(err, store.ErrNotFound) {
			// A device whose group the admin deleted is told so, for as long
			// as its tombstone lasts, so the app can say why it lost access
			// (docs/internal/plans/admin-group-management.md D7). A lookup
			// failure here only costs that explanation.
			if dead, terr := s.store.DeviceTombstoned(ctx, deviceID); terr == nil && dead {
				http.Error(w, "group deleted", http.StatusGone)
				return
			}
			// Also the answer for a device that was revoked while it was
			// away: its credential died with its record (SPEC §3.3 step 5).
			http.Error(w, "unknown device", http.StatusUnauthorized)
			return
		}
		if err != nil {
			s.logger.ErrorContext(ctx, "device lookup failed", slog.Any("error", err))
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	}

	sock, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: s.originPatterns,
	})
	if err != nil {
		// Accept has already written a response.
		s.logger.DebugContext(ctx, "websocket upgrade failed", slog.Any("error", err))
		return
	}
	// A frame carries at most one frame's worth of ciphertext, whatever the
	// entry cap: larger entries arrive in chunks (SPEC §4.3).
	sock.SetReadLimit(s.entries.FrameMaxBytes() + frameOverhead)

	c := newConn(sock, s.logger)
	c.protocolLevel = level
	s.sockets.Add(1)
	s.metrics.ConnectionOpened()
	defer func() {
		s.sockets.Add(-1)
		s.metrics.ConnectionClosed()
		s.hub.unregister(c)
		c.closeWith(websocket.StatusNormalClosure, "")
		// The request context is done by now; the clean-up of a join the
		// device gave up on still has to reach the store.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		s.abandonJoin(cleanup, c)
	}()

	if device.ID != "" {
		c.setIdentity(device.ID, device.GroupID)
		s.hub.register(c)
		s.onAuthenticated(ctx, c, device)
	}

	go c.writePump(ctx)
	go c.keepalive(ctx, s.pingInterval)
	s.readLoop(ctx, c)
}

// GroupDeletedCloseCode is the WebSocket close code a device's socket is
// closed with when the admin deletes its group. It is in the range RFC 6455
// leaves to applications, and mirrors the HTTP 410 the same device gets if it
// reconnects (docs/internal/plans/admin-group-management.md D7).
const GroupDeletedCloseCode websocket.StatusCode = 4410

// OnlineDevices reports which devices of a group hold a socket right now. It
// is for the admin UI's device list.
func (s *Server) OnlineDevices(groupID string) map[string]bool {
	return s.hub.online(groupID)
}

// OnlineLevels reports the protocol level each connected device of a group
// stated on its socket (SPEC §5.3), for the admin UI's device list.
func (s *Server) OnlineLevels(groupID string) map[string]uint32 {
	return s.hub.onlineLevels(groupID)
}

// CloseGroup closes every socket of a group the admin has just deleted, with
// GroupDeletedCloseCode. The store has already deleted the devices, so a
// reconnect is refused with 410.
func (s *Server) CloseGroup(groupID string) {
	n := s.hub.closeGroup(groupID, GroupDeletedCloseCode, "group deleted")
	if n > 0 {
		s.logger.Info("closed the connections of a deleted group",
			slog.String("group_id", groupID), slog.Int("connections", n))
	}
}

// AnnounceRename tells every connected device of a group its new display
// name. A device that is offline asks for it on its next connect
// (GroupInfoRequest).
func (s *Server) AnnounceRename(ctx context.Context, groupID, name string) {
	frame, err := encode(newCorrelationID(), tppv1.MessageType_MESSAGE_TYPE_GROUP_RENAMED,
		&tppv1.GroupRenamed{Name: name})
	if err != nil {
		s.logger.ErrorContext(ctx, "encoding group renamed event failed", slog.Any("error", err))
		return
	}
	s.hub.broadcast(groupID, frame)
}

// onAuthenticated runs the per-connection work that follows a successful
// identity check.
func (s *Server) onAuthenticated(ctx context.Context, c *conn, device store.Device) {
	if err := s.store.TouchLastSeen(ctx, device.ID, c.protocolLevel); err != nil {
		s.logger.WarnContext(ctx, "recording last seen failed",
			slog.String("device_id", device.ID), slog.Any("error", err))
	}

	s.deliverHeldJoins(ctx, c, device.ID)

	// A wrapped key waits for a device rather than requiring it to be online
	// during the rekey, so it is delivered on connect (SPEC §3.3). The client
	// compares epochs and ignores one it already has; the server cannot know
	// which epoch the device is running.
	key, err := s.store.GetWrappedKey(ctx, device.ID)
	if errors.Is(err, store.ErrNotFound) {
		return
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "reading wrapped key failed",
			slog.String("device_id", device.ID), slog.Any("error", err))
		return
	}
	frame, err := encode(newCorrelationID(), tppv1.MessageType_MESSAGE_TYPE_WRAPPED_KEY_AVAILABLE,
		&tppv1.WrappedKeyAvailable{Epoch: key.Epoch, WrappedGroupKey: key.Key})
	if err != nil {
		s.logger.ErrorContext(ctx, "encoding wrapped key event failed", slog.Any("error", err))
		return
	}
	c.send(frame)
}

// abandonJoin undoes a join whose device went away before it was handed the
// key: the user cancelled, or the app closed. The pairing and the device
// record made for the joiner are deleted, so the inviter cannot hand the
// group key to a device nobody is listening for, and no keyless row is left
// in the roster. An inviter that confirms afterwards is told the code
// expired. A join that completed or was turned down has no pairing left, and
// nothing happens.
func (s *Server) abandonJoin(ctx context.Context, c *conn) {
	token := c.joiningToken()
	if token == "" {
		return
	}
	deviceID, groupID := c.identity()
	pairing, err := s.store.GetPairing(ctx, token)
	if err != nil || pairing.JoinerDeviceID != deviceID {
		return
	}
	if err := s.store.DeletePairing(ctx, token); err != nil {
		s.logger.WarnContext(ctx, "deleting an abandoned pairing failed", slog.Any("error", err))
		return
	}
	s.removeDevice(ctx, groupID, deviceID)
	s.metrics.PairingEnded(PairingAbandoned)
	s.logger.InfoContext(ctx, "join abandoned before the key arrived",
		slog.String("group_id", groupID),
		slog.String("device_id", deviceID))
}

// deliverHeldJoins sends an inviting device the joins that arrived while it
// was offline (handlePairingJoin). A pairing that expired or was never
// joined since is skipped: the joiner's own wait has ended by then.
func (s *Server) deliverHeldJoins(ctx context.Context, c *conn, inviterID string) {
	tokens, err := s.store.TakeHeldJoins(ctx, inviterID)
	if err != nil {
		s.logger.ErrorContext(ctx, "reading held joins failed",
			slog.String("device_id", inviterID), slog.Any("error", err))
		return
	}
	for _, token := range tokens {
		pairing, err := s.store.GetPairing(ctx, token)
		if err != nil || pairing.InviterDeviceID != inviterID || pairing.JoinerDeviceID == "" {
			continue
		}
		joiner, err := s.store.GetDevice(ctx, pairing.JoinerDeviceID)
		if err != nil {
			continue
		}
		frame, err := encode(newCorrelationID(), tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_NOTICE, &tppv1.PairingJoinNotice{
			PairingToken:    pairing.Token,
			DeviceId:        joiner.ID,
			DeviceName:      joiner.Name,
			DevicePublicKey: joiner.PublicKey,
		})
		if err != nil {
			s.logger.ErrorContext(ctx, "encoding a held join failed", slog.Any("error", err))
			continue
		}
		c.send(frame)
	}
}

// readLoop reads frames until the socket closes.
func (s *Server) readLoop(ctx context.Context, c *conn) {
	for {
		typ, data, err := c.readFrame(ctx)
		if err != nil {
			s.logger.DebugContext(ctx, "websocket closed", slog.Any("reason", err))
			return
		}
		if typ != websocket.MessageBinary {
			// Every frame is a serialized Envelope; there is no text protocol
			// to fall back to (SPEC §5.1).
			c.closeWith(websocket.StatusUnsupportedData, "binary frames only")
			return
		}

		var env tppv1.Envelope
		if err := proto.Unmarshal(data, &env); err != nil {
			s.metrics.MessageHandled(tppv1.MessageType_MESSAGE_TYPE_UNSPECIFIED, tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 0)
			s.reply(ctx, c, "", nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "envelope could not be decoded"))
			continue
		}

		// A request being handled counts as activity: a slow one holds up
		// this loop, and the pong to any ping with it (see pingInterval).
		c.handling.Add(1)
		// The wall clock, not s.now: this is a duration for the metrics,
		// and s.now is the timestamp source tests pin.
		start := time.Now()
		frame, err := s.dispatch(ctx, c, &env)
		s.metrics.MessageHandled(env.GetType(), errorCode(err), time.Since(start))
		c.handling.Add(-1)
		c.touch()
		s.reply(ctx, c, env.GetId(), frame, err)
	}
}

// reply sends a handler's response, converting a failure into an Error frame
// that echoes the request id (SPEC §5.1).
func (s *Server) reply(ctx context.Context, c *conn, id string, frame []byte, err error) {
	if err == nil {
		if frame != nil {
			c.send(frame)
		}
		return
	}

	var we wireError
	if !errors.As(err, &we) {
		// Nothing about an internal failure is disclosed beyond the code.
		s.logger.ErrorContext(ctx, "handler failed", slog.String("envelope_id", id), slog.Any("error", err))
		we = wireError{code: tppv1.ErrorCode_ERROR_CODE_INTERNAL, msg: "internal error"}
	}

	errFrame, encodeErr := errorFrame(id, we.code, we.msg)
	if encodeErr != nil {
		s.logger.ErrorContext(ctx, "encoding error frame failed", slog.Any("error", encodeErr))
		return
	}
	c.send(errFrame)
}

// wireError is a failure that maps onto a protocol ErrorCode. Anything else a
// handler returns is an internal error the client learns nothing about.
type wireError struct {
	code tppv1.ErrorCode
	msg  string
}

func (e wireError) Error() string { return fmt.Sprintf("%s: %s", e.code, e.msg) }

func wireErrf(code tppv1.ErrorCode, format string, args ...any) error {
	return wireError{code: code, msg: fmt.Sprintf(format, args...)}
}
