package web

import (
	"testing"
)

// The guard must see itinerary-changed before htmx's body listener starts the
// request, otherwise that same event marks its own request dirty and the days
// region refreshes forever. Capture phase runs first.
// The live region must not pass hx-sync down to the buttons inside it.
func TestItineraryRefresh_NoLoopMarkup(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)

	pages := map[string]string{
		"planner": itinURL(ts.URL, id, ""),
		"tv":      tvURL(ts.URL, id, ""),
	}
	for name, u := range pages {
		status, body := getBody(t, u)
		if status != 200 {
			t.Fatalf("%s: status %d", name, status)
		}
		mustContain(t, body,
			`document.addEventListener('itinerary-changed', function () { if (busy) dirty = true; }, true);`,
			`hx-sync="this:drop"`,
			`hx-disinherit="hx-sync"`)
	}
}
