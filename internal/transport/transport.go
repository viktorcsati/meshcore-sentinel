package transport

import (
	"context"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// Transport abstracts the MeshCore radio link (serial/BLE/TCP bridge or mock).
type Transport interface {
	Events() <-chan protocol.InboundEvent
	Send(ctx context.Context, cmd protocol.OutboundCommand) error
	Connected() bool
	Close() error
}
