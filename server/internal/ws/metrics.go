package ws

import (
	"errors"
	"time"

	tppv1 "github.com/Mark7888/two-place-paste/pkg/tppclient/protogen/tppv1"
)

// Metrics is told what the transport does, for the relay's Prometheus metrics
// (SPEC §4.7). It is called on the request path, so an implementation must not
// block. Nothing passed to it identifies a group, a device or content.
type Metrics interface {
	// ConnectionOpened and ConnectionClosed bracket every WebSocket the
	// server accepts, authenticated or not.
	ConnectionOpened()
	ConnectionClosed()

	// MessageHandled is called once per request frame with the error code it
	// was answered with (ERROR_CODE_UNSPECIFIED for success) and how long the
	// handler took. A frame that is not an envelope at all is reported as
	// MESSAGE_TYPE_UNSPECIFIED.
	MessageHandled(typ tppv1.MessageType, code tppv1.ErrorCode, took time.Duration)

	// PairingEnded is called when a pairing reaches one of the results
	// below.
	PairingEnded(result string)
}

// The results PairingEnded reports.
const (
	// PairingCompleted is a joining device that received its wrapped key,
	// by either direction of pairing (SPEC §3.2).
	PairingCompleted = "completed"

	// PairingRejected is a join the inviting device turned down.
	PairingRejected = "rejected"

	// PairingAbandoned is a joining device that went away before its key
	// could reach it.
	PairingAbandoned = "abandoned"
)

// noMetrics is the Metrics of a server built without one.
type noMetrics struct{}

func (noMetrics) ConnectionOpened()                                                {}
func (noMetrics) ConnectionClosed()                                                {}
func (noMetrics) MessageHandled(tppv1.MessageType, tppv1.ErrorCode, time.Duration) {}
func (noMetrics) PairingEnded(string)                                              {}

// errorCode is the code a handler's error is answered with, as reply sends
// it: a wire error's own code, or INTERNAL for anything else.
func errorCode(err error) tppv1.ErrorCode {
	if err == nil {
		return tppv1.ErrorCode_ERROR_CODE_UNSPECIFIED
	}
	var we wireError
	if errors.As(err, &we) {
		return we.code
	}
	return tppv1.ErrorCode_ERROR_CODE_INTERNAL
}

// Stats is what the server's connections look like right now.
type Stats struct {
	// Sockets is every open WebSocket, authenticated or not.
	Sockets int
	// Devices is the devices holding an authenticated socket.
	Devices int
	// Groups is the groups with at least one device online.
	Groups int
}

// Stats reports the open connections across every group, for the relay's
// metrics.
func (s *Server) Stats() Stats {
	devices, groups := s.hub.counts()
	return Stats{
		Sockets: int(s.sockets.Load()),
		Devices: devices,
		Groups:  groups,
	}
}
