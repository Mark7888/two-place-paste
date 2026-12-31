package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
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
			"already worded": svc.relayError(i18n.T("errors.failed.listHistory"), perr),
		} {
			got := english(t, failureText(err, i18n.T("errors.relay.unreachable")))
			if got == "" || strings.Contains(got, relayWording) || strings.Contains(got, "ERROR_CODE") {
				t.Errorf("failureText(%s %v) = %q, want this app's own words", name, code, got)
			}
		}
	}
}

func TestFailureText(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"known", tppclient.ErrRateLimited, "errors.relay.rateLimited"},
		{"group deleted", fmt.Errorf("%w: %s", tppclient.ErrGroupDeleted, relayWording), "errors.relay.groupDeleted"},
		{"already worded", localui.Fail(502, errors.New(relayWording), i18n.T("errors.failed.upload")), "errors.failed.upload"},
		{"unknown", errors.New(relayWording), "errors.relay.connectionLost"},
	} {
		if got := failureText(tc.err, i18n.T("errors.relay.connectionLost")).Key; got != tc.want {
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
	if got, want := f.svc.Status(ctx).LastError.Key, "errors.failed.readLatest"; got != want {
		t.Errorf("after a relay error, Status().LastError = %q, want %q", got, want)
	}

	h.OnDisconnected(errors.New(relayWording))
	if got, want := f.svc.Status(ctx).LastError.Key, "errors.relay.connectionLost"; got != want {
		t.Errorf("after a disconnect, Status().LastError = %q, want %q", got, want)
	}
}
