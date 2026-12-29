package responder

import "github.com/viktorcsati/meshcore-sentinel/internal/protocol"

// Context holds the correlated packet metadata passed to responder handlers.
type Context struct {
	Event      protocol.InboundEvent
	PathHashes []string
	Hops       int
	SNR        float64
	RSSI       int
	BotName    string
	BotPubKey  string
	Origin     string
}

// Reply represents a candidate radio channel reply from a handler.
type Reply struct {
	ChannelIdx  int
	Text        string
	HandlerName string
}

// Handler defines a pluggable responder module (e.g. #ping, future !status).
type Handler interface {
	Name() string
	Handle(ctx Context) (Reply, bool)
}
