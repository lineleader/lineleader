package web

import (
	"sync"
	"testing"
	"time"
)

func recv(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	case <-time.After(time.Second):
		return false
	}
}

func TestHub_PublishReachesSubscribersOfThatTripOnly(t *testing.T) {
	h := newHub()
	a, cancelA := h.subscribe(1)
	defer cancelA()
	b, cancelB := h.subscribe(2)
	defer cancelB()

	h.publish(1)
	if !recv(a) {
		t.Fatal("subscriber of trip 1 did not get the publish")
	}
	select {
	case <-b:
		t.Fatal("subscriber of trip 2 got trip 1's publish")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestHub_BurstsCoalesceAndNeverBlock(t *testing.T) {
	h := newHub()
	ch, cancel := h.subscribe(1)
	defer cancel()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			h.publish(1)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("publish blocked on a slow subscriber")
	}
	if !recv(ch) {
		t.Fatal("no event after burst")
	}
	select {
	case <-ch:
		t.Fatal("burst was not coalesced into one event")
	default:
	}
}

func TestHub_CancelUnsubscribes(t *testing.T) {
	h := newHub()
	_, cancel := h.subscribe(1)
	cancel()
	cancel() // idempotent
	h.mu.Lock()
	n := len(h.subs)
	h.mu.Unlock()
	if n != 0 {
		t.Fatalf("subs map has %d entries after cancel, want 0", n)
	}
	h.publish(1) // must not panic
}

func TestHub_ConcurrentUse(t *testing.T) {
	h := newHub()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, cancel := h.subscribe(1)
			h.publish(1)
			cancel()
		}()
		go func() {
			defer wg.Done()
			h.publish(1)
		}()
	}
	wg.Wait()
}
