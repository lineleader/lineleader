package web

import "sync"

// hub is an in-process pub/sub keyed by trip id. The itinerary SSE endpoint
// subscribes; every itinerary mutation publishes. It is in-memory on purpose:
// lineleader runs as a single process, so every client of a trip is
// connected to the same hub. If the app is ever scaled to several processes
// this must move to something shared (e.g. Postgres LISTEN/NOTIFY).
type hub struct {
	mu   sync.Mutex
	subs map[int64]map[chan struct{}]struct{}
}

func newHub() *hub {
	return &hub{subs: make(map[int64]map[chan struct{}]struct{})}
}

// subscribe registers interest in tripID. The channel has a buffer of one, so
// a burst of publishes coalesces into a single pending notification. Call the
// returned cancel (idempotent) to unsubscribe.
func (h *hub) subscribe(tripID int64) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.subs[tripID] == nil {
		h.subs[tripID] = make(map[chan struct{}]struct{})
	}
	h.subs[tripID][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if set, ok := h.subs[tripID]; ok {
			delete(set, ch)
			if len(set) == 0 {
				delete(h.subs, tripID)
			}
		}
	}
}

// publish notifies every subscriber of tripID. It never blocks: a subscriber
// that has not consumed its previous notification already knows to refresh.
func (h *hub) publish(tripID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[tripID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
