package transport

import (
	"context"
	"errors"
	"sync"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// MockTransport is a deterministic offline Transport for unit and integration tests.
type MockTransport struct {
	mu        sync.Mutex
	events    chan protocol.InboundEvent
	sent      []protocol.OutboundCommand
	connected bool
	closed    bool
	sendErr   error
}

// NewMockTransport returns an open mock transport with the given buffer size.
func NewMockTransport(bufSize int) *MockTransport {
	if bufSize <= 0 {
		bufSize = 64
	}
	return &MockTransport{
		events:    make(chan protocol.InboundEvent, bufSize),
		connected: true,
	}
}

func (m *MockTransport) Events() <-chan protocol.InboundEvent { return m.events }

func (m *MockTransport) Send(_ context.Context, cmd protocol.OutboundCommand) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("mock transport closed")
	}
	if m.sendErr != nil {
		return m.sendErr
	}
	m.sent = append(m.sent, cmd)
	return nil
}

func (m *MockTransport) Connected() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.connected && !m.closed
}

func (m *MockTransport) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		m.closed = true
		m.connected = false
		close(m.events)
	}
	return nil
}

// Inject pushes an event into the mock inbound stream.
func (m *MockTransport) Inject(ev protocol.InboundEvent) {
	m.events <- ev
}

// InjectNDJSON decodes a single NDJSON line and pushes it into the stream.
func (m *MockTransport) InjectNDJSON(line []byte) error {
	ev, err := protocol.DecodeInbound(line)
	if err != nil {
		return err
	}
	m.events <- ev
	return nil
}

// Sent returns a copy of all outbound commands captured so far.
func (m *MockTransport) Sent() []protocol.OutboundCommand {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]protocol.OutboundCommand, len(m.sent))
	copy(out, m.sent)
	return out
}

// SetSendError injects an error returned by subsequent Send calls.
func (m *MockTransport) SetSendError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sendErr = err
}
