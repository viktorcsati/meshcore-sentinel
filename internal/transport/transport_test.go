package transport

import (
	"context"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestMockTransport(t *testing.T) {
	m := NewMockTransport(4)
	defer m.Close()

	if err := m.InjectNDJSON([]byte(`{"type":"channel_msg","sender":"Alice","text":"ping"}`)); err != nil {
		t.Fatalf("InjectNDJSON failed: %v", err)
	}
	ev := <-m.Events()
	if ev.Sender != "Alice" || ev.Text != "ping" {
		t.Fatalf("unexpected event: %+v", ev)
	}
	cmd := protocol.OutboundCommand{Cmd: protocol.CmdSendChannelMsg, ChannelIdx: 1, Text: "Pong @Alice"}
	if err := m.Send(context.Background(), cmd); err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if len(m.Sent()) != 1 || m.Sent()[0].Text != "Pong @Alice" {
		t.Fatalf("unexpected sent commands: %+v", m.Sent())
	}
}

func TestSubprocessTransportReadsNDJSON(t *testing.T) {
	tr, err := NewSubprocessTransport("sh", []string{"-c", `echo '{"type":"status","status":"ready"}'`}, nil)
	if err != nil {
		t.Fatalf("NewSubprocessTransport failed: %v", err)
	}
	defer tr.Close()

	select {
	case ev, ok := <-tr.Events():
		if !ok || ev.Type != protocol.EventStatus || ev.Status != "ready" {
			t.Fatalf("unexpected event (ok=%v): %+v", ok, ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for subprocess NDJSON event")
	}
}
