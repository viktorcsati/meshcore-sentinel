package responder

import "sync"

// Registry dispatches inbound contexts across registered handlers in order.
type Registry struct {
	mu       sync.RWMutex
	handlers []Handler
}

// NewRegistry creates an empty handler registry.
func NewRegistry() *Registry {
	return &Registry{}
}

// Register appends a non-nil handler to the registry.
func (r *Registry) Register(h Handler) {
	if h == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers = append(r.handlers, h)
}

// Handlers returns a snapshot of registered handler names.
func (r *Registry) Handlers() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, len(r.handlers))
	for i, h := range r.handlers {
		names[i] = h.Name()
	}
	return names
}

// Dispatch invokes registered handlers in order and returns the first match.
func (r *Registry) Dispatch(ctx Context) (Reply, bool) {
	r.mu.RLock()
	list := make([]Handler, len(r.handlers))
	copy(list, r.handlers)
	r.mu.RUnlock()

	for _, h := range list {
		if reply, ok := h.Handle(ctx); ok {
			if reply.HandlerName == "" {
				reply.HandlerName = h.Name()
			}
			return reply, true
		}
	}
	return Reply{}, false
}
