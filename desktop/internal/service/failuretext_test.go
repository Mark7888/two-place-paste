package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Mark7888/two-place-paste/desktop/internal/localui"
	"github.com/Mark7888/two-place-paste/pkg/tppclient"
	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
)

// relayWording stands for text the relay wrote: an Error frame's message or a
// WebSocket close reason. It belongs in a log and never on a screen.
const relayWording = "relay wording"

func TestFailureTextNeverQuotesTheRelay(t *testing.T) {
	t.Parallel()

	svc := newFixture(t).svc
	// 9999 stands for a code a newer relay knows and this build does not.
	codes := []tppv1.ErrorCode{9999}
	for code := range tppv1.ErrorCode_name {
		codes = append(codes, tppv1.ErrorCode(code))
	}
	for _, code := range codes {
		perr := &tppclient.ProtocolError{Code: code, Message: relayWording}
		for name, err := range map[string]error{
			"wrapped":        fmt.Errorf("read history: %w", perr),
			"already worded": svc.relayError("read history", perr),
		} {
			got := svc.failureText(err, unreachableMessage)
			if got == "" || strings.Contains(got, relayWording) || strings.Contains(got, "ERROR_CODE") {
				t.Errorf("failureText(%s %v) = %q, want this app's own words", name, code, got)
			}
		}
	}
}

func TestFailureText(t *testing.T) {
	t.Parallel()

	svc := newFixture(t).svc
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"known", tppclient.ErrRateLimited, "the relay is rate limiting; try again shortly"},
		{"group deleted", fmt.Errorf("%w: %s", tppclient.ErrGroupDeleted, relayWording), groupDeletedMessage},
		{"already worded", localui.Errorf(502, errors.New(relayWording), "the service could not sync"), "the service could not sync"},
		{"unknown", errors.New(relayWording), connectionLostMessage},
	} {
		if got := svc.failureText(tc.err, connectionLostMessage); got != tc.want {
			t.Errorf("%s: failureText() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestStatusNeverQuotesTheRelay covers both ways a relay's words could become
// Status().LastError: the status's own request, and a dropped connection.
func TestStatusNeverQuotesTheRelay(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	ctx := context.Background()
	h := f.svc.ClientHandlers()

	h.OnConnected()
	f.relay.mu.Lock()
	f.relay.getErr = &tppclient.ProtocolError{Code: tppv1.ErrorCode_ERROR_CODE_INTERNAL, Message: relayWording}
	f.relay.mu.Unlock()
	if got, want := f.svc.Status(ctx).LastError, "the service could not read the group's latest entry"; got != want {
		t.Errorf("after a relay error, Status().LastError = %q, want %q", got, want)
	}

	h.OnDisconnected(errors.New(relayWording))
	if got := f.svc.Status(ctx).LastError; got != connectionLostMessage {
		t.Errorf("after a disconnect, Status().LastError = %q, want %q", got, connectionLostMessage)
	}
}
