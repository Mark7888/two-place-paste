package tppclient_test

import (
	"errors"
	"testing"

	"github.com/Mark7888/two-place-paste/pkg/tppclient"
)

// TestPairingIntoAParkedGroup pairs one installation into the same group
// twice (/spec/crypto.md §10.1), through each way there is to get there.
func TestPairingIntoAParkedGroup(t *testing.T) {
	relay := startRelay(t)
	ctx := testContext(t)

	desktop, _ := newClient(t, "desktop", tppclient.Options{})
	if err := desktop.CreateGroup(ctx, relay.creationURL(t, "Home")); err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	phone, store := newClient(t, "phone", tppclient.Options{})
	pair(ctx, t, desktop, phone)
	waitFor(t, "the group's name", func() bool { return phone.State().GroupName == "Home" })
	first := phone.State()
	ref := phone.ActiveRef()
	if err := phone.ParkActive(); err != nil {
		t.Fatalf("ParkActive: %v", err)
	}
	if err := phone.Connect(ctx); err == nil {
		t.Fatal("Connect with no group succeeded")
	}
	devices := func() int {
		t.Helper()
		roster, err := desktop.Devices(ctx)
		if err != nil {
			t.Fatalf("Devices: %v", err)
		}
		return len(roster.Devices)
	}

	// The invitation names the group, so nothing reaches the relay.
	inv, err := desktop.StartPairing(ctx)
	if err != nil {
		t.Fatalf("StartPairing: %v", err)
	}
	var known *tppclient.KnownGroupError
	if err := phone.JoinPairing(ctx, inv.Payload); !errors.As(err, &known) {
		t.Fatalf("JoinPairing = %v, want a KnownGroupError", err)
	}
	if known.Group.Ref != ref || known.Group.GroupName != "Home" {
		t.Errorf("the known group = %+v, want Home", known.Group)
	}
	if got := devices(); got != 2 {
		t.Fatalf("the roster has %d devices after the refusal, want 2", got)
	}

	// Replace: the same invitation still works, and the old device is named.
	joined := make(chan error, 1)
	go func() { joined <- phone.RejoinPairing(ctx, inv.Payload) }()
	req, err := inv.Request(ctx)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if _, err := req.Confirm(ctx); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := <-joined; err != nil {
		t.Fatalf("RejoinPairing: %v", err)
	}
	if got := phone.State().ReplacedDeviceID; got != first.DeviceID {
		t.Errorf("ReplacedDeviceID = %q, want %q", got, first.DeviceID)
	}
	if parked := phone.ParkedGroups(); len(parked) != 0 {
		t.Errorf("ParkedGroups() = %+v, want none", parked)
	}
	if got := devices(); got != 3 {
		t.Fatalf("the roster has %d devices after pairing again, want 3", got)
	}

	// It is remembered across a restart, and gone once it is revoked.
	if err := phone.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	phone, err = tppclient.New(tppclient.Options{Keystore: store})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = phone.Close() })
	if err := phone.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	rev, err := phone.Revoke(ctx, phone.State().ReplacedDeviceID)
	if err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, err := rev.Confirm(ctx); err != nil {
		t.Fatalf("Confirm the revocation: %v", err)
	}
	if got := phone.State().ReplacedDeviceID; got != "" {
		t.Errorf("ReplacedDeviceID = %q after the revocation, want none", got)
	}
	if got := devices(); got != 2 {
		t.Errorf("the roster has %d devices, want 2", got)
	}

	// The other direction: the offer cannot say which group will accept it, so
	// the repeat is only seen at the end. The old device was revoked by
	// another member meanwhile, so there is nothing left to offer.
	second := phone.State().DeviceID
	if err := phone.ParkActive(); err != nil {
		t.Fatalf("ParkActive: %v", err)
	}
	rev, err = desktop.Revoke(ctx, second)
	if err != nil {
		t.Fatalf("Revoke the second device: %v", err)
	}
	if _, err := rev.Confirm(ctx); err != nil {
		t.Fatalf("Confirm the second revocation: %v", err)
	}
	offer, err := phone.StartOffer(ctx, relay.baseURL)
	if err != nil {
		t.Fatalf("StartOffer: %v", err)
	}
	accept, err := desktop.PrepareAcceptOffer(ctx, offer.Code)
	if err != nil {
		t.Fatalf("PrepareAcceptOffer: %v", err)
	}
	waited := make(chan error, 1)
	go func() { waited <- offer.Wait(ctx) }()
	if _, err := accept.Confirm(ctx); err != nil {
		t.Fatalf("Confirm the offer: %v", err)
	}
	if err := <-waited; err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if parked := phone.ParkedGroups(); len(parked) != 0 {
		t.Errorf("ParkedGroups() = %+v, want none", parked)
	}
	waitFor(t, "the revoked device to be forgotten", func() bool { return phone.State().ReplacedDeviceID == "" })
}
