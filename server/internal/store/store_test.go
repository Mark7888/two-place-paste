package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Mark7888/two-place-paste/server/internal/store"
)

// The suite below runs against every Store implementation. MemoryStore is the
// one the WebSocket tests use; RedisStore is the one that ships. They must not
// drift, so they answer the same questions here.
func forEachStore(t *testing.T, run func(t *testing.T, s store.Store)) {
	t.Helper()

	t.Run("memory", func(t *testing.T) {
		t.Parallel()
		run(t, store.NewMemoryStore())
	})
	t.Run("redis", func(t *testing.T) {
		t.Parallel()
		run(t, newTestRedisStore(t))
	})
}

func mustToken(ctx context.Context, t *testing.T, s store.Store) store.Token {
	t.Helper()
	tok, err := s.CreateToken(ctx, "test token")
	if err != nil {
		t.Fatalf("CreateToken() error = %v", err)
	}
	return tok
}

func TestTokenLifecycle(t *testing.T) {
	t.Parallel()

	forEachStore(t, func(t *testing.T, s store.Store) {
		ctx := context.Background()
		tok := mustToken(ctx, t, s)

		got, err := s.GetToken(ctx, tok.Value)
		if err != nil {
			t.Fatalf("GetToken() error = %v", err)
		}
		if got.Used {
			t.Errorf("GetToken().Used = true, want false")
		}
		if got.Name != "test token" {
			t.Errorf("GetToken().Name = %q, want %q", got.Name, "test token")
		}

		group, err := s.ConsumeToken(ctx, tok.Value)
		if err != nil {
			t.Fatalf("ConsumeToken() error = %v", err)
		}
		if group.ID != tok.Value {
			t.Errorf("ConsumeToken().ID = %q, want the token value %q", group.ID, tok.Value)
		}
		if group.Epoch != 1 {
			t.Errorf("ConsumeToken().Epoch = %d, want 1", group.Epoch)
		}

		if _, err := s.ConsumeToken(ctx, tok.Value); !errors.Is(err, store.ErrTokenConsumed) {
			t.Errorf("second ConsumeToken() error = %v, want %v", err, store.ErrTokenConsumed)
		}
		if _, err := s.ConsumeToken(ctx, "no-such-token"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("ConsumeToken(unknown) error = %v, want %v", err, store.ErrNotFound)
		}

		got, err = s.GetToken(ctx, tok.Value)
		if err != nil {
			t.Fatalf("GetToken() error = %v", err)
		}
		if !got.Used || got.GroupID != group.ID {
			t.Errorf("GetToken() = {Used:%v GroupID:%q}, want {Used:true GroupID:%q}", got.Used, got.GroupID, group.ID)
		}

		tokens, err := s.ListTokens(ctx)
		if err != nil {
			t.Fatalf("ListTokens() error = %v", err)
		}
		if len(tokens) == 0 {
			t.Errorf("ListTokens() returned no tokens, want at least the one just created")
		}
	})
}

// TestRevokeToken: an unused token can be revoked and then creates nothing; a
// used one cannot be, because its group already exists.
func TestRevokeToken(t *testing.T) {
	t.Parallel()

	forEachStore(t, func(t *testing.T, s store.Store) {
		ctx := context.Background()

		unused := mustToken(ctx, t, s)
		if err := s.RevokeToken(ctx, unused.Value); err != nil {
			t.Fatalf("RevokeToken(unused) error = %v", err)
		}
		if _, err := s.GetToken(ctx, unused.Value); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("GetToken(revoked) error = %v, want %v", err, store.ErrNotFound)
		}
		if _, err := s.ConsumeToken(ctx, unused.Value); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("ConsumeToken(revoked) error = %v, want %v", err, store.ErrNotFound)
		}
		tokens, err := s.ListTokens(ctx)
		if err != nil {
			t.Fatalf("ListTokens() error = %v", err)
		}
		for _, tok := range tokens {
			if tok.Value == unused.Value {
				t.Errorf("ListTokens() still lists the revoked token")
			}
		}
		if err := s.RevokeToken(ctx, unused.Value); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("second RevokeToken() error = %v, want %v", err, store.ErrNotFound)
		}

		used := mustToken(ctx, t, s)
		if _, err := s.ConsumeToken(ctx, used.Value); err != nil {
			t.Fatalf("ConsumeToken() error = %v", err)
		}
		if err := s.RevokeToken(ctx, used.Value); !errors.Is(err, store.ErrTokenConsumed) {
			t.Errorf("RevokeToken(used) error = %v, want %v", err, store.ErrTokenConsumed)
		}
		if got, err := s.GetToken(ctx, used.Value); err != nil || !got.Used {
			t.Errorf("GetToken(used) after a refused revoke = {Used:%v}, %v; want it untouched", got.Used, err)
		}
		if _, err := s.GetGroup(ctx, used.Value); err != nil {
			t.Errorf("GetGroup() after a refused revoke error = %v, want the group intact", err)
		}
	})
}

func TestCreateGroupWithDevice(t *testing.T) {
	t.Parallel()

	forEachStore(t, func(t *testing.T, s store.Store) {
		ctx := context.Background()
		tok := mustToken(ctx, t, s)

		created, err := s.CreateGroup(ctx, tok.Value, store.NewDevice{
			Name:            "laptop",
			PublicKey:       []byte("pubkey-1"),
			WrappedGroupKey: []byte("wrapped-1"),
		})
		if err != nil {
			t.Fatalf("CreateGroup() error = %v", err)
		}

		dev, err := s.GetDevice(ctx, created.Device.ID)
		if err != nil {
			t.Fatalf("GetDevice() error = %v", err)
		}
		if dev.Name != "laptop" || string(dev.PublicKey) != "pubkey-1" || dev.GroupID != created.Group.ID {
			t.Errorf("GetDevice() = %+v, want the device just created", dev)
		}
		if !dev.LastSeen.IsZero() {
			t.Errorf("GetDevice().LastSeen = %v, want the zero time for a device that never connected", dev.LastSeen)
		}

		key, err := s.GetWrappedKey(ctx, created.Device.ID)
		if err != nil {
			t.Fatalf("GetWrappedKey() error = %v", err)
		}
		if key.Epoch != 1 || string(key.Key) != "wrapped-1" {
			t.Errorf("GetWrappedKey() = {Epoch:%d Key:%q}, want {Epoch:1 Key:%q}", key.Epoch, key.Key, "wrapped-1")
		}

		if dev.ProtocolLevel != 0 {
			t.Errorf("GetDevice().ProtocolLevel = %d, want 0 for a device that never connected", dev.ProtocolLevel)
		}

		if err := s.TouchLastSeen(ctx, created.Device.ID, 2); err != nil {
			t.Fatalf("TouchLastSeen() error = %v", err)
		}
		dev, err = s.GetDevice(ctx, created.Device.ID)
		if err != nil {
			t.Fatalf("GetDevice() error = %v", err)
		}
		if dev.LastSeen.IsZero() {
			t.Errorf("GetDevice().LastSeen is zero after TouchLastSeen()")
		}
		if dev.ProtocolLevel != 2 {
			t.Errorf("GetDevice().ProtocolLevel = %d, want 2", dev.ProtocolLevel)
		}

		// A revoked device must not be resurrected by its own reconnect.
		if err := s.RemoveDevice(ctx, created.Group.ID, created.Device.ID); err != nil {
			t.Fatalf("RemoveDevice() error = %v", err)
		}
		if err := s.TouchLastSeen(ctx, created.Device.ID, 1); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("TouchLastSeen(removed) error = %v, want %v", err, store.ErrNotFound)
		}
		if _, err := s.GetWrappedKey(ctx, created.Device.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("GetWrappedKey(removed) error = %v, want %v", err, store.ErrNotFound)
		}
	})
}

func TestApplyRekey(t *testing.T) {
	t.Parallel()

	forEachStore(t, func(t *testing.T, s store.Store) {
		ctx := context.Background()
		tok := mustToken(ctx, t, s)

		created, err := s.CreateGroup(ctx, tok.Value, store.NewDevice{
			Name: "a", PublicKey: []byte("pk-a"), WrappedGroupKey: []byte("w-a"),
		})
		if err != nil {
			t.Fatalf("CreateGroup() error = %v", err)
		}
		gid, a := created.Group.ID, created.Device.ID

		b, err := s.AddDevice(ctx, gid, store.NewDevice{Name: "b", PublicKey: []byte("pk-b"), WrappedGroupKey: []byte("w-b")})
		if err != nil {
			t.Fatalf("AddDevice() error = %v", err)
		}
		c, err := s.AddDevice(ctx, gid, store.NewDevice{Name: "c", PublicKey: []byte("pk-c"), WrappedGroupKey: []byte("w-c")})
		if err != nil {
			t.Fatalf("AddDevice() error = %v", err)
		}

		devices, err := s.ListDevices(ctx, gid)
		if err != nil {
			t.Fatalf("ListDevices() error = %v", err)
		}
		if len(devices) != 3 {
			t.Fatalf("ListDevices() returned %d devices, want 3", len(devices))
		}

		tests := []struct {
			name    string
			epoch   uint64
			revoked string
			keys    []store.RekeyKey
			want    error
		}{
			{
				name: "stale epoch", epoch: 99, revoked: c.ID,
				keys: []store.RekeyKey{{DeviceID: a, Key: []byte("x")}, {DeviceID: b.ID, Key: []byte("x")}},
				want: store.ErrEpochConflict,
			},
			{
				name: "missing a remaining device", epoch: 1, revoked: c.ID,
				keys: []store.RekeyKey{{DeviceID: a, Key: []byte("x")}},
				want: store.ErrInvalidRekey,
			},
			{
				name: "key for the revoked device", epoch: 1, revoked: c.ID,
				keys: []store.RekeyKey{{DeviceID: a, Key: []byte("x")}, {DeviceID: b.ID, Key: []byte("x")}, {DeviceID: c.ID, Key: []byte("x")}},
				want: store.ErrInvalidRekey,
			},
			{
				// Checked last, so every case above fails for its own reason
				// although none of them carries a link either.
				name: "no store link", epoch: 1, revoked: c.ID,
				keys: []store.RekeyKey{{DeviceID: a, Key: []byte("x")}, {DeviceID: b.ID, Key: []byte("x")}},
				want: store.ErrStoreLinkRequired,
			},
			{
				name: "unknown revoked device", epoch: 1, revoked: "nobody",
				keys: []store.RekeyKey{{DeviceID: a, Key: []byte("x")}, {DeviceID: b.ID, Key: []byte("x")}},
				want: store.ErrNotFound,
			},
		}
		for _, tt := range tests {
			if _, err := s.ApplyRekey(ctx, gid, tt.revoked, tt.epoch, tt.keys, nil); !errors.Is(err, tt.want) {
				t.Errorf("ApplyRekey(%s) error = %v, want %v", tt.name, err, tt.want)
			}
			group, err := s.GetGroup(ctx, gid)
			if err != nil {
				t.Fatalf("GetGroup() error = %v", err)
			}
			if group.Epoch != 1 {
				t.Fatalf("after rejected ApplyRekey(%s), epoch = %d, want 1", tt.name, group.Epoch)
			}
		}

		group, err := s.ApplyRekey(ctx, gid, c.ID, 1, []store.RekeyKey{
			{DeviceID: a, Key: []byte("w2-a")},
			{DeviceID: b.ID, Key: []byte("w2-b")},
		}, []byte("link-into-2"))
		if err != nil {
			t.Fatalf("ApplyRekey() error = %v", err)
		}
		if group.Epoch != 2 {
			t.Errorf("ApplyRekey().Epoch = %d, want 2", group.Epoch)
		}
		links, err := s.(store.Items).StoreLinks(ctx, gid)
		if err != nil {
			t.Fatalf("StoreLinks() error = %v", err)
		}
		if len(links) != 1 || links[0].Epoch != 2 || string(links[0].Link) != "link-into-2" {
			t.Errorf("StoreLinks() = %+v, want the link into epoch 2", links)
		}
		for _, id := range []string{a, b.ID} {
			key, err := s.GetWrappedKey(ctx, id)
			if err != nil {
				t.Fatalf("GetWrappedKey(%s) error = %v", id, err)
			}
			if key.Epoch != 2 {
				t.Errorf("GetWrappedKey(%s).Epoch = %d, want 2", id, key.Epoch)
			}
		}
		if _, err := s.GetDevice(ctx, c.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("GetDevice(revoked) error = %v, want %v", err, store.ErrNotFound)
		}
		devices, err = s.ListDevices(ctx, gid)
		if err != nil {
			t.Fatalf("ListDevices() error = %v", err)
		}
		if len(devices) != 2 {
			t.Errorf("ListDevices() returned %d devices after revocation, want 2", len(devices))
		}
	})
}

func TestPairing(t *testing.T) {
	t.Parallel()

	forEachStore(t, func(t *testing.T, s store.Store) {
		ctx := context.Background()
		tok := mustToken(ctx, t, s)
		created, err := s.CreateGroup(ctx, tok.Value, store.NewDevice{Name: "inviter", PublicKey: []byte("pk")})
		if err != nil {
			t.Fatalf("CreateGroup() error = %v", err)
		}

		p, err := s.CreatePairing(ctx, created.Group.ID, created.Device.ID, time.Minute)
		if err != nil {
			t.Fatalf("CreatePairing() error = %v", err)
		}

		got, err := s.GetPairing(ctx, p.Token)
		if err != nil {
			t.Fatalf("GetPairing() error = %v", err)
		}
		if got.InviterDeviceID != created.Device.ID || got.GroupID != created.Group.ID {
			t.Errorf("GetPairing() = %+v, want inviter %q in group %q", got, created.Device.ID, created.Group.ID)
		}

		if _, err := s.ConsumePairing(ctx, p.Token, "joiner-1"); err != nil {
			t.Fatalf("ConsumePairing() error = %v", err)
		}
		if _, err := s.ConsumePairing(ctx, p.Token, "joiner-2"); !errors.Is(err, store.ErrPairingConsumed) {
			t.Errorf("second ConsumePairing() error = %v, want %v", err, store.ErrPairingConsumed)
		}
		if _, err := s.ConsumePairing(ctx, "no-such-pairing", "joiner"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("ConsumePairing(unknown) error = %v, want %v", err, store.ErrNotFound)
		}

		if err := s.DeletePairing(ctx, p.Token); err != nil {
			t.Fatalf("DeletePairing() error = %v", err)
		}
		if _, err := s.GetPairing(ctx, p.Token); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("GetPairing(deleted) error = %v, want %v", err, store.ErrNotFound)
		}
	})
}

// TestHeldJoins: joins held for an offline inviter are handed over once, and
// only to that inviter (SPEC §3.2 step 3).
func TestHeldJoins(t *testing.T) {
	t.Parallel()

	forEachStore(t, func(t *testing.T, s store.Store) {
		ctx := context.Background()
		inviter := uniqueName(t, "inviter")
		until := time.Now().Add(time.Minute)

		if got, err := s.TakeHeldJoins(ctx, inviter); err != nil || len(got) != 0 {
			t.Fatalf("TakeHeldJoins(nothing held) = %v, %v; want none", got, err)
		}
		for _, tok := range []string{"token-b", "token-a", "token-a"} {
			if err := s.HoldJoin(ctx, inviter, tok, until); err != nil {
				t.Fatalf("HoldJoin(%s) error = %v", tok, err)
			}
		}
		if err := s.HoldJoin(ctx, uniqueName(t, "someone-else"), "token-c", until); err != nil {
			t.Fatalf("HoldJoin(other inviter) error = %v", err)
		}

		got, err := s.TakeHeldJoins(ctx, inviter)
		if err != nil {
			t.Fatalf("TakeHeldJoins() error = %v", err)
		}
		slices.Sort(got)
		if want := []string{"token-a", "token-b"}; !slices.Equal(got, want) {
			t.Errorf("TakeHeldJoins() = %v, want %v", got, want)
		}
		if again, err := s.TakeHeldJoins(ctx, inviter); err != nil || len(again) != 0 {
			t.Errorf("second TakeHeldJoins() = %v, %v; want none: a held join is handed over once", again, err)
		}
	})
}

// TestPairingOffer is the mirror of TestPairing: there the member mints and
// the joiner consumes, here the joiner mints and the member consumes.
func TestPairingOffer(t *testing.T) {
	t.Parallel()

	forEachStore(t, func(t *testing.T, s store.Store) {
		ctx := context.Background()
		tok := mustToken(ctx, t, s)
		created, err := s.CreateGroup(ctx, tok.Value, store.NewDevice{
			Name: "member", PublicKey: []byte("pk-member"), WrappedGroupKey: []byte("wrapped-member"),
		})
		if err != nil {
			t.Fatalf("CreateGroup() error = %v", err)
		}

		offer, err := s.CreateOffer(ctx, "joiner", []byte("pk-joiner"), time.Minute)
		if err != nil {
			t.Fatalf("CreateOffer() error = %v", err)
		}

		got, err := s.GetOffer(ctx, offer.Code)
		if err != nil {
			t.Fatalf("GetOffer() error = %v", err)
		}
		if got.DeviceName != "joiner" || string(got.PublicKey) != "pk-joiner" {
			t.Errorf("GetOffer() = %+v, want the offered name and key", got)
		}
		if got.DeviceID != "" {
			t.Errorf("GetOffer().DeviceID = %q, want empty before any accept", got.DeviceID)
		}

		// A key that is not the offered one is refused, and nothing is written:
		// this is the check that keeps a relay from substituting a key of its
		// own for the one the member read out of band.
		if _, _, err := s.AcceptOffer(ctx, offer.Code, created.Group.ID, []byte("pk-somebody-else"), []byte("wrapped")); !errors.Is(err, store.ErrOfferKeyMismatch) {
			t.Errorf("AcceptOffer(wrong key) error = %v, want %v", err, store.ErrOfferKeyMismatch)
		}
		devices, err := s.ListDevices(ctx, created.Group.ID)
		if err != nil {
			t.Fatalf("ListDevices() error = %v", err)
		}
		if len(devices) != 1 {
			t.Fatalf("group has %d devices after a refused accept, want 1", len(devices))
		}

		accepted, device, err := s.AcceptOffer(ctx, offer.Code, created.Group.ID, []byte("pk-joiner"), []byte("wrapped-joiner"))
		if err != nil {
			t.Fatalf("AcceptOffer() error = %v", err)
		}
		if accepted.DeviceID != device.ID || accepted.GroupID != created.Group.ID {
			t.Errorf("AcceptOffer() offer = %+v, want it to name device %q in group %q",
				accepted, device.ID, created.Group.ID)
		}
		if device.Name != "joiner" || string(device.PublicKey) != "pk-joiner" {
			t.Errorf("AcceptOffer() device = %+v, want the offered name and key", device)
		}

		// The device is a member, with its wrapped key at the group's epoch.
		key, err := s.GetWrappedKey(ctx, device.ID)
		if err != nil {
			t.Fatalf("GetWrappedKey() error = %v", err)
		}
		if key.Epoch != created.Group.Epoch || string(key.Key) != "wrapped-joiner" {
			t.Errorf("GetWrappedKey() = %+v, want epoch %d and the member's bytes", key, created.Group.Epoch)
		}
		roster, err := s.ListDevices(ctx, created.Group.ID)
		if err != nil {
			t.Fatalf("ListDevices() error = %v", err)
		}
		if len(roster) != 2 {
			t.Errorf("group has %d devices, want 2", len(roster))
		}

		// One offer, one device: a second accept is refused whoever sends it.
		if _, _, err := s.AcceptOffer(ctx, offer.Code, created.Group.ID, []byte("pk-joiner"), []byte("wrapped-again")); !errors.Is(err, store.ErrOfferConsumed) {
			t.Errorf("second AcceptOffer() error = %v, want %v", err, store.ErrOfferConsumed)
		}
		if _, _, err := s.AcceptOffer(ctx, "no-such-offer", created.Group.ID, []byte("pk-joiner"), []byte("wrapped")); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("AcceptOffer(unknown) error = %v, want %v", err, store.ErrNotFound)
		}

		if err := s.DeleteOffer(ctx, offer.Code); err != nil {
			t.Fatalf("DeleteOffer() error = %v", err)
		}
		if _, err := s.GetOffer(ctx, offer.Code); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("GetOffer(deleted) error = %v, want %v", err, store.ErrNotFound)
		}
	})
}

// TestPairingOfferExpires proves the TTL is enforced on read rather than only
// declared: an expired offer is indistinguishable from one that never existed.
func TestPairingOfferExpires(t *testing.T) {
	t.Parallel()

	forEachStore(t, func(t *testing.T, s store.Store) {
		ctx := context.Background()
		tok := mustToken(ctx, t, s)
		created, err := s.CreateGroup(ctx, tok.Value, store.NewDevice{Name: "member", PublicKey: []byte("pk-member")})
		if err != nil {
			t.Fatalf("CreateGroup() error = %v", err)
		}

		offer, err := s.CreateOffer(ctx, "joiner", []byte("pk-joiner"), time.Millisecond)
		if err != nil {
			t.Fatalf("CreateOffer() error = %v", err)
		}
		time.Sleep(20 * time.Millisecond)

		if _, err := s.GetOffer(ctx, offer.Code); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("GetOffer(expired) error = %v, want %v", err, store.ErrNotFound)
		}
		if _, _, err := s.AcceptOffer(ctx, offer.Code, created.Group.ID, []byte("pk-joiner"), []byte("wrapped")); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("AcceptOffer(expired) error = %v, want %v", err, store.ErrNotFound)
		}
	})
}
