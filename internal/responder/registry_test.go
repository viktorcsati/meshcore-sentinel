package responder

import "testing"

type stubHandler struct {
	name  string
	match bool
	text  string
}

func (s stubHandler) Name() string { return s.name }
func (s stubHandler) Handle(ctx Context) (Reply, bool) {
	if !s.match {
		return Reply{}, false
	}
	return Reply{ChannelIdx: ctx.Event.ChannelIdx, Text: s.text}, true
}

func TestRegistryDispatchOrder(t *testing.T) {
	reg := NewRegistry()
	reg.Register(stubHandler{name: "skip", match: false})
	reg.Register(stubHandler{name: "first", match: true, text: "one"})
	reg.Register(stubHandler{name: "second", match: true, text: "two"})

	if got := reg.Handlers(); len(got) != 3 || got[1] != "first" {
		t.Fatalf("unexpected handlers list: %v", got)
	}
	reply, ok := reg.Dispatch(Context{})
	if !ok || reply.HandlerName != "first" || reply.Text != "one" {
		t.Fatalf("unexpected dispatch result (ok=%v): %+v", ok, reply)
	}
}
