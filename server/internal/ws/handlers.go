package ws

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
	"github.com/Mark7888/two-place-paste/server/internal/entries"
	"github.com/Mark7888/two-place-paste/server/internal/store"
)

// dispatch routes one decoded envelope to its handler and returns the frame to
// send back, if any.
//
// Four message types are legal without a device identity. Three are the ways
// a device acquires one (SPEC §3.1, §3.2, and the joiner-emitted direction of
// docs/internal/plans/joiner-emitted-pairing.md); the fourth, HelloRequest,
// only asks what the relay supports, which a device about to pair needs to
// know (SPEC §5.3). Everything else needs an authenticated connection.
func (s *Server) dispatch(ctx context.Context, c *conn, env *tppv1.Envelope) ([]byte, error) {
	switch env.GetType() {
	case tppv1.MessageType_MESSAGE_TYPE_HELLO_REQUEST:
		return s.handleHello(env)
	case tppv1.MessageType_MESSAGE_TYPE_CREATE_GROUP_REQUEST:
		return s.handleCreateGroup(ctx, c, env)
	case tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REQUEST:
		return s.handlePairingJoin(ctx, c, env)
	case tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_REQUEST:
		return s.handlePairingOffer(ctx, c, env)
	}

	deviceID, groupID := c.identity()
	if deviceID == "" {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED,
			"this connection has no device identity")
	}

	switch env.GetType() {
	case tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_REQUEST:
		return s.handlePairingStart(ctx, env, deviceID, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_PAIRING_WRAPPED_KEY_UPLOAD:
		return s.handlePairingWrappedKey(ctx, env, deviceID, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REJECT:
		return s.handlePairingJoinReject(ctx, env, deviceID, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_ACCEPT_REQUEST:
		return s.handlePairingOfferAccept(ctx, env, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_REQUEST:
		return s.handleDeviceList(ctx, env, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_GROUP_INFO_REQUEST:
		return s.handleGroupInfo(ctx, env, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_REKEY_REQUEST:
		return s.handleRekey(ctx, env, deviceID, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_REQUEST:
		return s.handleEntryPut(ctx, env, deviceID, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_REQUEST:
		return s.handleEntryLatest(ctx, env, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_ENTRY_HISTORY_REQUEST:
		return s.handleEntryHistory(ctx, env, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_REQUEST:
		return s.handleEntryFetch(ctx, env, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_ENTRY_LIMITS_REQUEST:
		return s.handleEntryLimits(env)
	case tppv1.MessageType_MESSAGE_TYPE_ENTRY_UPLOAD_BEGIN_REQUEST:
		return s.handleUploadBegin(ctx, env, deviceID, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_ENTRY_UPLOAD_CHUNK_REQUEST:
		return s.handleUploadChunk(ctx, env, deviceID, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_ENTRY_UPLOAD_ABORT_REQUEST:
		return s.handleUploadAbort(ctx, env, deviceID, groupID)
	case tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_CHUNK_REQUEST:
		return s.handleEntryFetchChunk(ctx, env, groupID)
	default:
		if frame, ok, err := s.storeHandler(ctx, env, deviceID, groupID); ok {
			return frame, err
		}
		// An unknown type is answered, never met with a closed socket
		// (SPEC §5.1).
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_UNSUPPORTED_MESSAGE,
			"message type %s is not handled by the server", env.GetType())
	}
}

// handleCreateGroup turns a creation token into a group and its first device
// (SPEC §3.1 steps 4-5).
func (s *Server) handleCreateGroup(ctx context.Context, c *conn, env *tppv1.Envelope) ([]byte, error) {
	var req tppv1.CreateGroupRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if req.GetToken() == "" || len(req.GetDevicePublicKey()) == 0 || len(req.GetWrappedGroupKey()) == 0 {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"token, device_public_key and wrapped_group_key are all required")
	}

	created, err := s.store.CreateGroup(ctx, req.GetToken(), store.NewDevice{
		Name:            req.GetDeviceName(),
		PublicKey:       req.GetDevicePublicKey(),
		WrappedGroupKey: req.GetWrappedGroupKey(),
	})
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_NOT_FOUND, "no such creation token")
	case errors.Is(err, store.ErrTokenConsumed):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED, "this token has already created a group")
	case err != nil:
		return nil, fmt.Errorf("create group from token: %w", err)
	}

	c.setIdentity(created.Device.ID, created.Group.ID)
	s.hub.register(c)
	s.logger.InfoContext(ctx, "group created",
		slog.String("group_id", created.Group.ID),
		slog.String("device_id", created.Device.ID))

	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_CREATE_GROUP_RESPONSE, &tppv1.CreateGroupResponse{
		GroupId:  created.Group.ID,
		DeviceId: created.Device.ID,
		Epoch:    created.Group.Epoch,
	})
}

// handlePairingStart mints a pairing token for an already-paired device
// (SPEC §3.2 step 1).
func (s *Server) handlePairingStart(ctx context.Context, env *tppv1.Envelope, deviceID, groupID string) ([]byte, error) {
	p, err := s.store.CreatePairing(ctx, groupID, deviceID, s.pairingTTL)
	if err != nil {
		return nil, fmt.Errorf("start pairing: %w", err)
	}
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_PAIRING_START_RESPONSE, &tppv1.PairingStartResponse{
		PairingToken:    p.Token,
		ExpiresAtUnixMs: p.ExpiresAt.UnixMilli(),
	})
}

// handlePairingJoin registers a joining device and notifies the inviter
// (SPEC §3.2 steps 2-3).
//
// The joiner gets no response here: it is waiting for PairingComplete, which
// arrives once the inviter has wrapped the group key for it. Only a failure is
// answered on this envelope.
func (s *Server) handlePairingJoin(ctx context.Context, c *conn, env *tppv1.Envelope) ([]byte, error) {
	var req tppv1.PairingJoinRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if req.GetPairingToken() == "" || len(req.GetDevicePublicKey()) == 0 {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"pairing_token and device_public_key are both required")
	}

	pairing, err := s.store.GetPairing(ctx, req.GetPairingToken())
	switch {
	case errors.Is(err, store.ErrNotFound):
		// Expired and never-existed are the same answer; the token is short
		// lived by design (SPEC §3.2).
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED, "pairing token is expired or unknown")
	case err != nil:
		return nil, fmt.Errorf("look up pairing: %w", err)
	}
	if pairing.JoinerDeviceID != "" {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED, "pairing token has already been used")
	}

	device, err := s.store.AddDevice(ctx, pairing.GroupID, store.NewDevice{
		Name:      req.GetDeviceName(),
		PublicKey: req.GetDevicePublicKey(),
	})
	if err != nil {
		return nil, fmt.Errorf("add joining device: %w", err)
	}

	// The claim on the token is what makes it single-use, and it is taken
	// after the device exists so the notice can name it. A loser of the race
	// leaves nothing behind.
	if _, err := s.store.ConsumePairing(ctx, req.GetPairingToken(), device.ID); err != nil {
		s.removeDevice(ctx, pairing.GroupID, device.ID)
		if errors.Is(err, store.ErrPairingConsumed) {
			return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED, "pairing token has already been used")
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED, "pairing token is expired or unknown")
		}
		return nil, fmt.Errorf("claim pairing token: %w", err)
	}

	notice, err := encode(newCorrelationID(), tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_NOTICE, &tppv1.PairingJoinNotice{
		PairingToken:    pairing.Token,
		DeviceId:        device.ID,
		DeviceName:      device.Name,
		DevicePublicKey: device.PublicKey,
	})
	if err != nil {
		s.removeDevice(ctx, pairing.GroupID, device.ID)
		return nil, err
	}
	// The joiner is routable before the inviter is told about it. The inviter
	// answers the notice on its own goroutine and may upload the wrapped key
	// before this one runs another statement; if the hub did not know the
	// device yet, step 5 would be dropped as undeliverable and the joiner
	// would wait forever for a key that was already sent.
	c.setIdentity(device.ID, pairing.GroupID)
	c.setJoining(pairing.Token)
	s.hub.register(c)

	if !s.hub.sendTo(pairing.InviterDeviceID, notice) {
		// Step 4 needs the inviter, which is often offline right now: Android
		// drops its socket the moment the app leaves the screen (SPEC §5.2),
		// and the user has just left it to carry the code to this device. The
		// join is held instead of failed, the joiner keeps waiting on this
		// socket, and the notice goes out when the inviter connects
		// (deliverHeldJoins), as long as the pairing lives.
		if err := s.store.HoldJoin(ctx, pairing.InviterDeviceID, pairing.Token, pairing.ExpiresAt); err != nil {
			return nil, fmt.Errorf("hold the join until the inviter connects: %w", err)
		}
		// The inviter may have connected between the failed send and the
		// hold, and found nothing held. One more send covers that; if both
		// arrive, the inviter acts on the first and drops the second.
		if s.hub.sendTo(pairing.InviterDeviceID, notice) {
			s.logger.InfoContext(ctx, "device joined pairing",
				slog.String("group_id", pairing.GroupID),
				slog.String("device_id", device.ID))
			return nil, nil
		}
		s.logger.InfoContext(ctx, "device joined pairing; held until the inviting device connects",
			slog.String("group_id", pairing.GroupID),
			slog.String("device_id", device.ID))
		return nil, nil
	}
	if s.afterPairingNotice != nil {
		s.afterPairingNotice()
	}

	s.logger.InfoContext(ctx, "device joined pairing",
		slog.String("group_id", pairing.GroupID),
		slog.String("device_id", device.ID))
	return nil, nil
}

// handlePairingJoinReject is the inviter turning a join down (SPEC §3.2 step
// 4). The device record made for the joiner at join time and the pairing are
// deleted, and the waiting joiner is told, so it stops at once rather than
// at its own timeout and leaves no keyless row in the roster.
func (s *Server) handlePairingJoinReject(ctx context.Context, env *tppv1.Envelope, deviceID, groupID string) ([]byte, error) {
	var req tppv1.PairingJoinReject
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	pairing, err := s.store.GetPairing(ctx, req.GetPairingToken())
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED, "pairing token is expired or unknown")
	case err != nil:
		return nil, fmt.Errorf("look up pairing: %w", err)
	}
	if pairing.InviterDeviceID != deviceID {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_PERMISSION_DENIED, "only the inviting device may turn this join down")
	}
	if pairing.JoinerDeviceID == "" || pairing.JoinerDeviceID != req.GetDeviceId() {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_NOT_FOUND, "no device has joined with this pairing token")
	}

	if err := s.store.DeletePairing(ctx, pairing.Token); err != nil {
		return nil, fmt.Errorf("delete the turned-down pairing: %w", err)
	}
	s.removeDevice(ctx, groupID, pairing.JoinerDeviceID)

	frame, err := errorFrame("", tppv1.ErrorCode_ERROR_CODE_JOIN_REJECTED, "the inviting device turned this join down")
	if err != nil {
		return nil, err
	}
	// Best effort: a joiner that already gave up has nothing to be told.
	s.hub.sendTo(pairing.JoinerDeviceID, frame)
	s.metrics.PairingEnded(PairingRejected)

	s.logger.InfoContext(ctx, "join turned down",
		slog.String("group_id", groupID),
		slog.String("device_id", pairing.JoinerDeviceID))
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_PAIRING_JOIN_REJECT, &tppv1.PairingJoinReject{})
}

// handlePairingWrappedKey relays the inviter's wrapped group key to the joiner
// (SPEC §3.2 steps 4-5). The server cannot unwrap it.
func (s *Server) handlePairingWrappedKey(ctx context.Context, env *tppv1.Envelope, deviceID, groupID string) ([]byte, error) {
	var req tppv1.PairingWrappedKeyUpload
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if len(req.GetWrappedGroupKey()) == 0 {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "wrapped_group_key is required")
	}

	pairing, err := s.store.GetPairing(ctx, req.GetPairingToken())
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED, "pairing token is expired or unknown")
	case err != nil:
		return nil, fmt.Errorf("look up pairing: %w", err)
	}
	if pairing.InviterDeviceID != deviceID {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_PERMISSION_DENIED, "only the inviting device may complete this pairing")
	}
	if pairing.JoinerDeviceID == "" || pairing.JoinerDeviceID != req.GetDeviceId() {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_NOT_FOUND, "no device has joined with this pairing token")
	}

	group, err := s.store.GetGroup(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("read group: %w", err)
	}
	if err := s.store.SetWrappedKey(ctx, pairing.JoinerDeviceID, store.WrappedKey{
		Epoch: group.Epoch,
		Key:   req.GetWrappedGroupKey(),
	}); err != nil {
		return nil, fmt.Errorf("store wrapped key for the joining device: %w", err)
	}
	if err := s.store.DeletePairing(ctx, pairing.Token); err != nil {
		s.logger.WarnContext(ctx, "deleting completed pairing failed", slog.Any("error", err))
	}

	complete := &tppv1.PairingComplete{
		GroupId:         groupID,
		DeviceId:        pairing.JoinerDeviceID,
		Epoch:           group.Epoch,
		WrappedGroupKey: req.GetWrappedGroupKey(),
	}
	joinerFrame, err := encode(newCorrelationID(), tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, complete)
	if err != nil {
		return nil, err
	}
	// Delivery stays best effort: the key is durable in the store, so a joiner
	// that genuinely disconnected picks it up on next connect, exactly like a
	// device that missed a rekey (SPEC §3.3). Telling the inviter would only
	// invite it to undo a pairing that is already complete and recoverable.
	// A joiner that is merely not registered yet is a bug rather than a
	// reconnect, which is why the drop is no longer silent.
	if !s.hub.sendTo(pairing.JoinerDeviceID, joinerFrame) {
		s.logger.WarnContext(ctx, "pairing completion could not be pushed to the joining device",
			slog.String("group_id", groupID),
			slog.String("device_id", pairing.JoinerDeviceID))
	}

	s.metrics.PairingEnded(PairingCompleted)
	s.logger.InfoContext(ctx, "device paired",
		slog.String("group_id", groupID),
		slog.String("device_id", pairing.JoinerDeviceID))

	// The same message acknowledges the inviter's upload, echoing its id: the
	// wire contract has no separate ack and the inviter authored every field.
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, complete)
}

// offersPerConn bounds how many pairing offers one unauthenticated socket may
// mint. Minting is the only thing this server does for a caller that has
// proved nothing at all, so it is the only frame here with a limit of its own;
// a legitimate joiner mints one, and shows a second only if the first expired.
const offersPerConn = 5

// handlePairingOffer registers an offer minted by a device that holds no group
// key, so that a member can admit it
// (docs/internal/plans/joiner-emitted-pairing.md §3 steps 1-2).
//
// This is the mirror of handlePairingStart, and the connection it arrives on is
// deliberately not authenticated: a device with no group key is exactly the
// device this exists for. The socket stays open afterwards — PairingComplete is
// pushed to it once a member accepts, and the hub routes on the offer code
// because there is no device identity to route on yet.
func (s *Server) handlePairingOffer(ctx context.Context, c *conn, env *tppv1.Envelope) ([]byte, error) {
	var req tppv1.PairingOfferRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if len(req.GetDevicePublicKey()) == 0 {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "device_public_key is required")
	}

	offer, err := s.store.CreateOffer(ctx, req.GetDeviceName(), req.GetDevicePublicKey(), s.pairingTTL)
	if err != nil {
		return nil, fmt.Errorf("create pairing offer: %w", err)
	}
	if n := c.addOffer(offer.Code); n > offersPerConn {
		// Counted after the mint so the record carries a TTL and expires on its
		// own; the caller gets nothing back, so nothing can be shown or used.
		if delErr := s.store.DeleteOffer(ctx, offer.Code); delErr != nil {
			s.logger.WarnContext(ctx, "deleting a rate-limited pairing offer failed", slog.Any("error", delErr))
		}
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_RATE_LIMITED,
			"this connection has minted %d pairing offers; reconnect before minting another", offersPerConn)
	}
	s.hub.waitForOffer(offer.Code, c)

	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_PAIRING_OFFER_RESPONSE, &tppv1.PairingOfferResponse{
		OfferCode:       offer.Code,
		ExpiresAtUnixMs: offer.ExpiresAt.UnixMilli(),
	})
}

// handlePairingOfferAccept admits the offered device into the accepting
// member's group (docs/internal/plans/joiner-emitted-pairing.md §3 steps 5-7).
//
// Accepting hands over the group key, so this is legal only on an
// authenticated connection — the dispatch above is what enforces that. The
// public key is checked against the stored offer byte for byte inside the
// store's atomic accept: the member wrapped to a key it read out of band, and
// a relay that substituted one would have to make it match an offer it did not
// create.
func (s *Server) handlePairingOfferAccept(ctx context.Context, env *tppv1.Envelope, groupID string) ([]byte, error) {
	var req tppv1.PairingOfferAcceptRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if req.GetOfferCode() == "" || len(req.GetDevicePublicKey()) == 0 || len(req.GetWrappedGroupKey()) == 0 {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"offer_code, device_public_key and wrapped_group_key are all required")
	}

	// One operation: the offer is checked and consumed, the device is created
	// and its wrapped key is stored, or none of it happens. Two members racing
	// to accept the same offer therefore admit exactly one device.
	offer, device, err := s.store.AcceptOffer(ctx, req.GetOfferCode(), groupID,
		req.GetDevicePublicKey(), req.GetWrappedGroupKey())
	switch {
	case errors.Is(err, store.ErrOfferConsumed):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOKEN_CONSUMED, "this pairing offer has already admitted a device")
	case errors.Is(err, store.ErrOfferKeyMismatch):
		// Named plainly: the member wrapped to a key that is not the one the
		// offering device registered, and completing would hand out a key
		// nobody can open.
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"device_public_key is not the key this pairing offer was made with")
	case errors.Is(err, store.ErrNotFound):
		// Expired and never-existed are the same answer, as for a pairing
		// token: the code is short lived by design.
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOKEN_EXPIRED, "pairing offer is expired or unknown")
	case err != nil:
		return nil, fmt.Errorf("accept pairing offer: %w", err)
	}

	group, err := s.store.GetGroup(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("read group: %w", err)
	}

	// The epoch is the group's, read after the accept: the member wrapped at
	// the epoch it believed current, and a rekey that landed in between makes
	// the unwrap fail on the joiner rather than silently install a key from a
	// generation the group has left. That is the same window the inviter-side
	// hand-off has, and it closes the same way — the user tries again.
	complete := &tppv1.PairingComplete{
		GroupId:         groupID,
		DeviceId:        device.ID,
		Epoch:           group.Epoch,
		WrappedGroupKey: req.GetWrappedGroupKey(),
	}
	joinerFrame, err := encode(newCorrelationID(), tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, complete)
	if err != nil {
		return nil, err
	}
	if !s.hub.sendToOffer(offer.Code, joinerFrame) {
		// The offering device is gone, and unlike a device that missed a rekey
		// it has nothing to come back to: it holds no identity and no key. The
		// admission is undone so the group does not keep a member that can
		// never read anything.
		s.removeDevice(ctx, groupID, device.ID)
		s.hub.forgetOffer(offer.Code)
		if delErr := s.store.DeleteOffer(ctx, offer.Code); delErr != nil {
			s.logger.WarnContext(ctx, "deleting an unclaimed pairing offer failed", slog.Any("error", delErr))
		}
		s.metrics.PairingEnded(PairingAbandoned)
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_NOT_FOUND, "the offering device is not connected")
	}
	s.metrics.PairingEnded(PairingCompleted)

	s.logger.InfoContext(ctx, "device admitted from a pairing offer",
		slog.String("group_id", groupID),
		slog.String("device_id", device.ID))

	// The same message acknowledges the accepting member, echoing its id: the
	// wire contract has no separate ack, and this is how the member learns the
	// identifier of the device it just admitted.
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_PAIRING_COMPLETE, complete)
}

// handleGroupInfo returns the group's display name, as the server admin set
// it, and the operator's website. Both are chosen by whoever runs the relay,
// not clipboard content (SPEC §2.3, §4.4).
func (s *Server) handleGroupInfo(ctx context.Context, env *tppv1.Envelope, groupID string) ([]byte, error) {
	group, err := s.store.GetGroup(ctx, groupID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_NOT_FOUND, "no such group")
	}
	if err != nil {
		return nil, fmt.Errorf("read group info: %w", err)
	}
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_GROUP_INFO_RESPONSE, &tppv1.GroupInfoResponse{
		Name:        group.Name,
		OperatorUrl: s.operatorURL,
	})
}

// handleDeviceList returns the roster a client must render before it may offer
// to revoke anything (SPEC §3.3 steps 1-2).
func (s *Server) handleDeviceList(ctx context.Context, env *tppv1.Envelope, groupID string) ([]byte, error) {
	group, err := s.store.GetGroup(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("read group: %w", err)
	}
	devices, err := s.store.ListDevices(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}

	resp := &tppv1.DeviceListResponse{Epoch: group.Epoch, Devices: make([]*tppv1.Device, 0, len(devices))}
	for _, d := range devices {
		resp.Devices = append(resp.Devices, &tppv1.Device{
			DeviceId:        d.ID,
			Name:            d.Name,
			PublicKey:       d.PublicKey,
			CreatedAtUnixMs: d.CreatedAt.UnixMilli(),
			LastSeenUnixMs:  unixMilliOrZero(d.LastSeen),
		})
	}
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_DEVICE_LIST_RESPONSE, resp)
}

// handleRekey revokes one device and re-keys every remaining one atomically
// (SPEC §3.3 steps 4-5).
func (s *Server) handleRekey(ctx context.Context, env *tppv1.Envelope, deviceID, groupID string) ([]byte, error) {
	var req tppv1.RekeyRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if req.GetRevokedDeviceId() == "" {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "revoked_device_id is required")
	}
	if req.GetRevokedDeviceId() == deviceID {
		// A device revoking itself would leave the group with no way to hand
		// the new key to anyone, including the caller.
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "a device may not revoke itself")
	}

	keys := make([]store.RekeyKey, 0, len(req.GetWrappedKeys()))
	for _, k := range req.GetWrappedKeys() {
		if k.GetDeviceId() == "" || len(k.GetWrappedGroupKey()) == 0 {
			return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "every wrapped key needs a device id and a key")
		}
		keys = append(keys, store.RekeyKey{DeviceID: k.GetDeviceId(), Key: k.GetWrappedGroupKey()})
	}
	// The link is opaque here; its length is fixed (/spec/crypto.md §7a.2).
	// A client that predates the store sends none, and the store refuses
	// that once it has checked everything else.
	if n := len(req.GetStoreLink()); n != 0 && n != storeLinkSize {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"store_link must be empty or %d bytes", storeLinkSize)
	}

	group, err := s.store.ApplyRekey(ctx, groupID, req.GetRevokedDeviceId(), req.GetExpectedEpoch(), keys, req.GetStoreLink())
	switch {
	case errors.Is(err, store.ErrStoreLinkRequired):
		// A client that predates the store cannot seal the link. Its rekey
		// would leave store items unreadable, and the remaining devices
		// would refuse the key it made (/spec/crypto.md §7.1).
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_CLIENT_OUTDATED,
			"update the app to revoke devices in this group")
	case errors.Is(err, store.ErrEpochConflict):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_EPOCH_CONFLICT,
			"the group has moved past epoch %d; refetch the roster and retry", req.GetExpectedEpoch())
	case errors.Is(err, store.ErrInvalidRekey):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"the request must carry exactly one wrapped key per remaining device")
	case errors.Is(err, store.ErrNotFound):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_NOT_FOUND, "no such device in this group")
	case err != nil:
		return nil, fmt.Errorf("apply rekey: %w", err)
	}

	s.logger.InfoContext(ctx, "device revoked",
		slog.String("group_id", groupID),
		slog.String("device_id", req.GetRevokedDeviceId()),
		slog.Uint64("epoch", group.Epoch))

	// The revoked device's socket goes down immediately after the store has
	// deleted its record, so the credential and the connection die together
	// (SPEC §3.3 step 5).
	s.hub.closeDevice(req.GetRevokedDeviceId(), s.logger)

	s.fanOutRekey(ctx, groupID, req.GetRevokedDeviceId(), group.Epoch, keys)

	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_REKEY_RESPONSE, &tppv1.RekeyResponse{Epoch: group.Epoch})
}

// fanOutRekey tells the group what happened and hands each remaining device
// its own copy of the new key. A device that is offline receives nothing here
// and picks its key up on connect (SPEC §3.3).
func (s *Server) fanOutRekey(ctx context.Context, groupID, revokedID string, epoch uint64, keys []store.RekeyKey) {
	events := []struct {
		typ tppv1.MessageType
		msg proto.Message
	}{
		{tppv1.MessageType_MESSAGE_TYPE_EPOCH_CHANGED, &tppv1.EpochChanged{Epoch: epoch, RevokedDeviceId: revokedID}},
		{tppv1.MessageType_MESSAGE_TYPE_DEVICE_REVOKED, &tppv1.DeviceRevoked{DeviceId: revokedID, Epoch: epoch}},
	}
	for _, e := range events {
		frame, err := encode(newCorrelationID(), e.typ, e.msg)
		if err != nil {
			s.logger.ErrorContext(ctx, "encoding rekey event failed", slog.Any("error", err))
			continue
		}
		s.hub.broadcast(groupID, frame, revokedID)
	}

	for _, k := range keys {
		frame, err := encode(newCorrelationID(), tppv1.MessageType_MESSAGE_TYPE_WRAPPED_KEY_AVAILABLE,
			&tppv1.WrappedKeyAvailable{Epoch: epoch, WrappedGroupKey: k.Key})
		if err != nil {
			s.logger.ErrorContext(ctx, "encoding wrapped key event failed", slog.Any("error", err))
			continue
		}
		s.hub.sendTo(k.DeviceID, frame)
	}
}

// handleEntryPut stores one encrypted clipboard item (SPEC §4.3, §6).
func (s *Server) handleEntryPut(ctx context.Context, env *tppv1.Envelope, deviceID, groupID string) ([]byte, error) {
	var req tppv1.EntryPutRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if err := s.checkEpoch(ctx, groupID, req.GetEpoch()); err != nil {
		if handle := req.GetUploadHandle(); handle != "" {
			// The group was re-keyed mid-upload. The client must seal the
			// entry again under the new key, so this upload is dead; give its
			// room back now rather than at the timeout.
			_ = s.entries.AbortUpload(ctx, groupID, deviceID, handle)
		}
		return nil, err
	}

	if handle := req.GetUploadHandle(); handle != "" {
		meta, err := s.entries.CommitUploadWithHeader(ctx, groupID, deviceID, handle, req.GetEntryId(), req.GetEpoch(), int64(req.GetSize()), req.GetHeader()) //nolint:gosec // a size beyond int64 fails the match
		if err != nil {
			return nil, s.uploadError(err)
		}
		s.announceEntry(ctx, groupID, deviceID, meta)
		return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_RESPONSE, &tppv1.EntryPutResponse{
			Meta: entryMeta(meta),
		})
	}

	ciphertext := req.GetCiphertext()
	declared := int64(req.GetSize())
	if declared == 0 {
		declared = int64(len(ciphertext))
	}

	// The id comes from the client because it is bound into the ciphertext's
	// associated data before the entry is sealed (/spec/crypto.md §5.3): the
	// server could not supply one in time. It is opaque here, but it is also a
	// key and a blob filename, so entries validates it and refuses a duplicate
	// rather than overwriting anything.
	meta, err := s.entries.PutWithHeader(ctx, groupID, req.GetEpoch(), req.GetEntryId(), req.GetHeader(), declared, bytes.NewReader(ciphertext))
	switch {
	case errors.Is(err, entries.ErrInvalidID):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"entry_id must match [A-Za-z0-9_-]{1,%d}", entries.MaxIDLen)
	case errors.Is(err, entries.ErrInvalidHeader):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"header must be empty, %d or %d bytes", entries.HeaderSize, entries.HeaderV2Size)
	case errors.Is(err, entries.ErrEntryExists):
		// Not a collision a client should ever hit with 128 bits of
		// randomness, and not something to paper over: retrying with a new id
		// is the caller's choice, not the server's.
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"entry_id is already in use")
	case errors.Is(err, entries.ErrTooLarge):
		limits := s.entries.Limits()
		switch {
		case declared > limits.MaxEntryBytes:
			return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOO_LARGE,
				"ciphertext of %d bytes exceeds the per-entry cap of %d", declared, limits.MaxEntryBytes)
		case declared > limits.SingleFrameMaxBytes:
			return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOO_LARGE,
				"ciphertext of %d bytes does not fit one frame (%d); upload it in chunks", declared, limits.SingleFrameMaxBytes)
		}
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOO_LARGE,
			"ciphertext of %d bytes is larger than the relay's storage limit", declared)
	case errors.Is(err, entries.ErrQuotaExceeded):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_QUOTA_EXCEEDED,
			"the relay's storage is full; try again shortly")
	case errors.Is(err, entries.ErrSizeMismatch):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"declared size %d does not match the %d bytes received", declared, len(ciphertext))
	case err != nil:
		return nil, fmt.Errorf("put entry: %w", err)
	}

	s.announceEntry(ctx, groupID, deviceID, meta)
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_PUT_RESPONSE, &tppv1.EntryPutResponse{
		Meta: entryMeta(meta),
	})
}

// announceEntry tells the author's peers that the group has a new latest
// entry. Metadata only: whether to fetch it is each client's decision (SPEC
// §6), and a device that is offline is not owed the announcement — it asks for
// the latest entry when its user does.
func (s *Server) announceEntry(ctx context.Context, groupID, authorID string, meta entries.Meta) {
	frame, err := encode(newCorrelationID(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_ADDED,
		&tppv1.EntryAdded{Meta: entryMeta(meta)})
	if err != nil {
		s.logger.ErrorContext(ctx, "encoding entry added event failed", slog.Any("error", err))
		return
	}
	s.hub.broadcast(groupID, frame, authorID)
}

// AnnounceEviction tells every connected device of a group — the author of
// the entry that needed the room included — that an entry was evicted to stay
// within the storage limit. It is the entries service's OnEvict hook.
//
// Like EntryAdded it is a courtesy to whoever is online: a device that misses
// it finds the entry gone when it next lists or fetches.
func (s *Server) AnnounceEviction(ctx context.Context, groupID, entryID string) {
	frame, err := encode(newCorrelationID(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_EVICTED,
		&tppv1.EntryEvicted{EntryId: entryID})
	if err != nil {
		s.logger.ErrorContext(ctx, "encoding entry evicted event failed", slog.Any("error", err))
		return
	}
	s.hub.broadcast(groupID, frame)
}

// handleEntryLatest returns the group's newest entry. The ciphertext travels
// with it only when it is stored inline; otherwise the client fetches it
// (SPEC §4.3, §6).
func (s *Server) handleEntryLatest(ctx context.Context, env *tppv1.Envelope, groupID string) ([]byte, error) {
	meta, ciphertext, err := s.entries.Latest(ctx, groupID)
	if errors.Is(err, entries.ErrNotFound) {
		// An empty group is not an error: a new device starts empty and must
		// be told so plainly (SPEC §3.2).
		return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_RESPONSE, &tppv1.EntryLatestResponse{})
	}
	if err != nil {
		return nil, fmt.Errorf("read latest entry: %w", err)
	}
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_LATEST_RESPONSE, &tppv1.EntryLatestResponse{
		Meta:       entryMeta(meta),
		Ciphertext: ciphertext,
	})
}

// handleEntryHistory lists entry metadata. History is only ever pulled; the
// server never pushes it (SPEC §6).
func (s *Server) handleEntryHistory(ctx context.Context, env *tppv1.Envelope, groupID string) ([]byte, error) {
	var req tppv1.EntryHistoryRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}

	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = s.defaultHistoryLimit
	}
	if limit > s.maxHistoryLimit {
		limit = s.maxHistoryLimit
	}

	var before time.Time
	if ms := req.GetBeforeUnixMs(); ms > 0 {
		before = time.UnixMilli(ms).UTC()
	}

	metas, next, err := s.entries.History(ctx, groupID, limit, before)
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}

	resp := &tppv1.EntryHistoryResponse{Entries: make([]*tppv1.EntryMeta, 0, len(metas))}
	for _, m := range metas {
		resp.Entries = append(resp.Entries, entryMeta(m))
	}
	resp.NextBeforeUnixMs = unixMilliOrZero(next)
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_HISTORY_RESPONSE, resp)
}

// handleEntryFetch pulls one entry's ciphertext by id.
func (s *Server) handleEntryFetch(ctx context.Context, env *tppv1.Envelope, groupID string) ([]byte, error) {
	var req tppv1.EntryFetchRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}

	meta, ciphertext, err := s.entries.Fetch(ctx, groupID, req.GetEntryId())
	if errors.Is(err, entries.ErrNotFound) {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_NOT_FOUND, "no such entry")
	}
	if errors.Is(err, entries.ErrTooLarge) {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOO_LARGE,
			"the entry does not fit one frame; fetch it with EntryFetchChunkRequest")
	}
	if err != nil {
		return nil, fmt.Errorf("fetch entry: %w", err)
	}
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_RESPONSE, &tppv1.EntryFetchResponse{
		Meta:       entryMeta(meta),
		Ciphertext: ciphertext,
	})
}

// checkEpoch refuses a write sealed under an epoch other than the group's
// current one (SPEC §3.3).
func (s *Server) checkEpoch(ctx context.Context, groupID string, epoch uint64) error {
	group, err := s.store.GetGroup(ctx, groupID)
	if err != nil {
		return fmt.Errorf("read group: %w", err)
	}
	if epoch != group.Epoch {
		return wireErrf(tppv1.ErrorCode_ERROR_CODE_EPOCH_CONFLICT,
			"entry is encrypted under epoch %d but the group runs at %d", epoch, group.Epoch)
	}
	return nil
}

// handleEntryLimits states the relay's entry limits (SPEC §4.3).
func (s *Server) handleEntryLimits(env *tppv1.Envelope) ([]byte, error) {
	l := s.entries.Limits()
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_LIMITS_RESPONSE, &tppv1.EntryLimitsResponse{
		MaxEntryBytes:       uint64(l.MaxEntryBytes),       //nolint:gosec // configured, positive
		SingleFrameMaxBytes: uint64(l.SingleFrameMaxBytes), //nolint:gosec // configured, positive
		ChunkBytes:          uint64(l.ChunkBytes),          //nolint:gosec // configured, positive
		InlineMaxBytes:      uint64(l.InlineMaxBytes),      //nolint:gosec // configured, positive
		HeaderV2:            true,
	})
}

// handleUploadBegin starts a chunked upload. Room is reserved here, so a full
// relay refuses before any chunk is sent.
func (s *Server) handleUploadBegin(ctx context.Context, env *tppv1.Envelope, deviceID, groupID string) ([]byte, error) {
	var req tppv1.EntryUploadBeginRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if err := s.checkEpoch(ctx, groupID, req.GetEpoch()); err != nil {
		return nil, err
	}
	if req.GetSize() > uint64(s.entries.MaxBytes()) { //nolint:gosec // configured, positive
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_TOO_LARGE,
			"ciphertext of %d bytes exceeds the per-entry cap of %d", req.GetSize(), s.entries.MaxBytes())
	}
	info, err := s.entries.BeginUpload(ctx, groupID, deviceID, req.GetEpoch(), req.GetEntryId(), int64(req.GetSize())) //nolint:gosec // bounded above
	if err != nil {
		return nil, s.uploadError(err)
	}
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_UPLOAD_BEGIN_RESPONSE, &tppv1.EntryUploadBeginResponse{
		UploadHandle: info.Handle,
		EntryId:      info.EntryID,
		ChunkBytes:   uint64(info.ChunkBytes), //nolint:gosec // configured, positive
	})
}

// handleUploadChunk stores one chunk and acknowledges it.
func (s *Server) handleUploadChunk(ctx context.Context, env *tppv1.Envelope, deviceID, groupID string) ([]byte, error) {
	var req tppv1.EntryUploadChunkRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	// The store's uploads share this message: the handle says whose it is.
	if s.items != nil && s.items.OwnsUpload(req.GetUploadHandle()) {
		received, err := s.items.WriteChunk(ctx, groupID, deviceID, req.GetUploadHandle(), req.GetIndex(), req.GetData())
		if err != nil {
			return nil, storeWireError(err)
		}
		return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_UPLOAD_CHUNK_RESPONSE, &tppv1.EntryUploadChunkResponse{
			ReceivedBytes: uint64(received), //nolint:gosec // non-negative
		})
	}
	received, err := s.entries.WriteChunk(ctx, groupID, deviceID, req.GetUploadHandle(), req.GetIndex(), req.GetData())
	if err != nil {
		return nil, s.uploadError(err)
	}
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_UPLOAD_CHUNK_RESPONSE, &tppv1.EntryUploadChunkResponse{
		ReceivedBytes: uint64(received), //nolint:gosec // non-negative
	})
}

// handleUploadAbort abandons an upload. An unknown handle is not an error.
func (s *Server) handleUploadAbort(ctx context.Context, env *tppv1.Envelope, deviceID, groupID string) ([]byte, error) {
	var req tppv1.EntryUploadAbortRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if s.items != nil && s.items.OwnsUpload(req.GetUploadHandle()) {
		if err := s.items.AbortUpload(ctx, groupID, deviceID, req.GetUploadHandle()); err != nil {
			return nil, fmt.Errorf("abort store upload: %w", err)
		}
	} else if err := s.entries.AbortUpload(ctx, groupID, deviceID, req.GetUploadHandle()); err != nil {
		return nil, fmt.Errorf("abort upload: %w", err)
	}
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_UPLOAD_ABORT_RESPONSE, &tppv1.EntryUploadAbortResponse{})
}

// handleEntryFetchChunk returns one range of an entry's ciphertext.
func (s *Server) handleEntryFetchChunk(ctx context.Context, env *tppv1.Envelope, groupID string) ([]byte, error) {
	var req tppv1.EntryFetchChunkRequest
	if err := decode(env, &req); err != nil {
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "payload could not be decoded")
	}
	if req.GetOffset() > uint64(s.entries.MaxBytes()) { //nolint:gosec // configured, positive
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "offset is past the end of the entry")
	}
	length := int64(min(req.GetLength(), uint64(s.entries.FrameMaxBytes())))                                //nolint:gosec // bounded by the frame cap
	meta, data, err := s.entries.FetchRange(ctx, groupID, req.GetEntryId(), int64(req.GetOffset()), length) //nolint:gosec // bounded above
	switch {
	case errors.Is(err, entries.ErrNotFound):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_NOT_FOUND, "no such entry")
	case errors.Is(err, entries.ErrInvalidRange):
		return nil, wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "offset is past the end of the entry")
	case err != nil:
		return nil, fmt.Errorf("fetch entry range: %w", err)
	}
	return encode(env.GetId(), tppv1.MessageType_MESSAGE_TYPE_ENTRY_FETCH_CHUNK_RESPONSE, &tppv1.EntryFetchChunkResponse{
		Meta:   entryMeta(meta),
		Offset: req.GetOffset(),
		Data:   data,
	})
}

// uploadError maps the chunked path's errors to wire errors.
func (s *Server) uploadError(err error) error {
	switch {
	case errors.Is(err, entries.ErrUploadNotFound):
		return wireErrf(tppv1.ErrorCode_ERROR_CODE_NOT_FOUND,
			"no such upload: it finished, timed out, or belongs to another device")
	case errors.Is(err, entries.ErrInvalidChunk),
		errors.Is(err, entries.ErrUploadMismatch),
		errors.Is(err, entries.ErrNotChunked):
		// The message names the expected index, size or id, which is
		// the client's own data and nothing of anyone else's.
		return wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "%s", unwrapMessage(err))
	case errors.Is(err, entries.ErrInvalidID):
		return wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"entry_id must match [A-Za-z0-9_-]{1,%d}", entries.MaxIDLen)
	case errors.Is(err, entries.ErrInvalidHeader):
		return wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT,
			"header must be empty, %d or %d bytes", entries.HeaderSize, entries.HeaderV2Size)
	case errors.Is(err, entries.ErrEntryExists):
		return wireErrf(tppv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "entry_id is already in use")
	case errors.Is(err, entries.ErrTooLarge):
		return wireErrf(tppv1.ErrorCode_ERROR_CODE_TOO_LARGE,
			"the entry is larger than the relay's storage limit")
	case errors.Is(err, entries.ErrQuotaExceeded):
		return wireErrf(tppv1.ErrorCode_ERROR_CODE_QUOTA_EXCEEDED,
			"the relay's storage is full; try again shortly")
	case errors.Is(err, entries.ErrTooManyUploads):
		return wireErrf(tppv1.ErrorCode_ERROR_CODE_RATE_LIMITED,
			"this device has too many uploads in progress; finish or abort one")
	}
	return fmt.Errorf("upload: %w", err)
}

// unwrapMessage is an error's text without the operation prefixes that wrap
// it on the way up: the part after the last "entries: ".
func unwrapMessage(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, "entries: "); i >= 0 {
		return msg[i+len("entries: "):]
	}
	return msg
}

// removeDevice undoes a half-finished pairing. A failure is logged and not
// propagated: the caller is already returning an error to the client.
func (s *Server) removeDevice(ctx context.Context, groupID, deviceID string) {
	if err := s.store.RemoveDevice(ctx, groupID, deviceID); err != nil {
		s.logger.ErrorContext(ctx, "rolling back a failed pairing failed",
			slog.String("group_id", groupID),
			slog.String("device_id", deviceID),
			slog.Any("error", err))
	}
}

// entryMeta converts internal metadata to the wire form. Content type,
// filename and plaintext size are inside the ciphertext and appear nowhere
// here (SPEC §2.3).
func entryMeta(m entries.Meta) *tppv1.EntryMeta {
	return &tppv1.EntryMeta{
		EntryId:         m.ID,
		Epoch:           m.Epoch,
		Size:            uint64(m.Size),
		CreatedAtUnixMs: m.CreatedAt.UnixMilli(),
		ExpiresAtUnixMs: m.ExpiresAt.UnixMilli(),
		Inline:          m.Inline(),
		Header:          m.Header,
	}
}

func unixMilliOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// newCorrelationID returns the id of a server-pushed event. It correlates with
// nothing; it exists so that every frame on the wire has one (SPEC §5.1).
func newCorrelationID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("ws: crypto/rand: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}
