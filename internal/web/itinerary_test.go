package web

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lineleader/lineleader/internal/dvc"
	"github.com/lineleader/lineleader/internal/itinerary"
	"github.com/lineleader/lineleader/internal/ledger"
)

// itinTrip creates a trip Jan 5-9 2026 (no stays) and returns its id.
func itinTrip(t *testing.T, base string) int64 {
	t.Helper()
	return createTripViaForm(t, base, url.Values{
		"name": {"Itin trip"}, "from": {"2026-01-05"}, "to": {"2026-01-09"}, "min_nights": {"3"},
	})
}

func itinURL(base string, tripID int64, suffix string) string {
	return fmt.Sprintf("%s/trips/%d/itinerary%s", base, tripID, suffix)
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func getBody(t *testing.T, u string) (int, string) {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, readBody(t, resp)
}

func postBody(t *testing.T, u string, v url.Values) (*http.Response, string) {
	t.Helper()
	resp, err := http.PostForm(u, v)
	if err != nil {
		t.Fatal(err)
	}
	return resp, readBody(t, resp)
}

func mustContain(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(body, s) {
			t.Errorf("body missing %q\n%s", s, body)
		}
	}
}

func mustNotContain(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if strings.Contains(body, s) {
			t.Errorf("body unexpectedly contains %q", s)
		}
	}
}

func addItem(t *testing.T, base string, tripID int64, v url.Values) *http.Response {
	t.Helper()
	resp, _ := postBody(t, itinURL(base, tripID, "/items"), v)
	if resp.StatusCode != 200 || resp.Header.Get("HX-Trigger") != "itinerary-changed" {
		t.Fatalf("add item: status %d, HX-Trigger %q", resp.StatusCode, resp.Header.Get("HX-Trigger"))
	}
	return resp
}

func TestItineraryPage_FallsBackToTripWindowWithoutStays(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)

	status, body := getBody(t, itinURL(ts.URL, id, ""))
	if status != 200 {
		t.Fatalf("status %d", status)
	}
	mustContain(t, body, `<aside id="panel"`, `id="itinerary-days"`, "Itin trip",
		fmt.Sprintf(`href="/trips/%d"`, id), fmt.Sprintf(`href="/trips/%d/tv"`, id),
		"Mon, Jan 5", "Fri, Jan 9", "Nothing planned",
		fmt.Sprintf(`new EventSource('/trips/%d/itinerary/events')`, id),
		fmt.Sprintf(`hx-get="/trips/%d/itinerary/days"`, id), `hx-trigger="itinerary-changed from:body"`)
	if n := strings.Count(body, `class="it-day"`); n != 5 {
		t.Errorf("%d day cards, want 5", n)
	}
	mustNotContain(t, body, "Lightning Lane selections open")
}

func TestItineraryPage_UsesStayRangeResortAndLLOpens(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	_, err := store.AddStay(context.Background(), ledger.TripStay{
		TripID: id, Resort: "Bay Lake Tower", RoomType: "Studio",
		CheckIn: dateParse(t, "2026-01-06"), CheckOut: dateParse(t, "2026-01-08"), Nights: 2, Points: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, body := getBody(t, itinURL(ts.URL, id, "/days"))
	if n := strings.Count(body, `class="it-day"`); n != 3 {
		t.Errorf("%d day cards, want 3 (check-in through check-out)", n)
	}
	mustContain(t, body, "Bay Lake Tower", "Lightning Lane selections open", "Dec 30, 2025", "Tue, Jan 6")
	mustNotContain(t, body, "Mon, Jan 5")
}

func TestItineraryDays_IsFragmentOnly(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	status, body := getBody(t, itinURL(ts.URL, id, "/days"))
	if status != 200 {
		t.Fatal(status)
	}
	mustContain(t, body, `<div id="itinerary-days"`)
	mustNotContain(t, body, "<html", "EventSource")
}

func TestItineraryCRUD_EveryKind(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	base := ts.URL

	forms := []url.Values{
		{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}},
		{"kind": {"dining"}, "day": {"2026-01-06"}, "title": {"Tiffins"}, "meal_slot": {"dinner"}, "party_size": {"4"}, "confirmation": {"CONF123"}},
		{"kind": {"meal"}, "day": {"2026-01-06"}, "meal_slot": {"breakfast"}, "meal_source": {"packed"}, "title": {"Bagels"}},
		{"kind": {"lightning_lane"}, "day": {"2026-01-06"}, "title": {"Flight of Passage"}, "park": {"AK"}, "ll_pass": {"single"}, "start": {"11:00"}, "end": {"12:00"}},
		{"kind": {"transport"}, "day": {"2026-01-06"}, "transport_mode": {"monorail"}, "origin": {"Bay Lake Tower"}, "destination": {"Magic Kingdom"}},
		{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"Bring ponchos"}, "notes": {"it may rain"}},
	}
	for _, f := range forms {
		resp := addItem(t, base, id, f)
		_ = resp
	}
	_, body := getBody(t, itinURL(base, id, "/days"))
	mustContain(t, body, "Animal Kingdom", "Tiffins", "CONF123", "Bagels", "Packed", "Flight of Passage",
		"Monorail", "Bay Lake Tower → Magic Kingdom", "Bring ponchos", "it may rain", "Nothing planned")
	for _, k := range []string{"it-kind-park", "it-kind-dining", "it-kind-meal", "it-kind-lightning_lane", "it-kind-transport", "it-kind-note"} {
		mustContain(t, body, k)
	}

	items, err := store.ListItineraryItems(context.Background(), id)
	if err != nil || len(items) != 6 {
		t.Fatalf("items = %d, err %v", len(items), err)
	}
	var dining, ll itinerary.Item
	for _, it := range items {
		switch it.Kind {
		case itinerary.KindDining:
			dining = it
		case itinerary.KindLightningLane:
			ll = it
		}
	}
	if dining.Booked || ll.Booked {
		t.Fatal("new items must start not booked")
	}
	mustContain(t, body, "Not booked")

	// Toggle booked for dining and LL straight from the grid.
	for _, it := range []itinerary.Item{dining, ll} {
		resp, _ := postBody(t, itinURL(base, id, fmt.Sprintf("/items/%d/booked", it.ID)), url.Values{"booked": {"true"}})
		if resp.StatusCode != 200 || resp.Header.Get("HX-Trigger") != "itinerary-changed" {
			t.Fatalf("toggle: %d %q", resp.StatusCode, resp.Header.Get("HX-Trigger"))
		}
	}
	_, body = getBody(t, itinURL(base, id, "/days"))
	if strings.Contains(body, "Not booked") {
		t.Error("grid still shows Not booked after toggling both")
	}
	mustContain(t, body, "Dining: 1 of 1 booked")
	postBody(t, itinURL(base, id, fmt.Sprintf("/items/%d/booked", dining.ID)), url.Values{"booked": {"false"}})
	got, _ := store.GetItineraryItem(context.Background(), id, dining.ID)
	if got.Booked {
		t.Error("toggle false did not unbook")
	}

	// Edit form carries the values and a Delete button; update round-trips.
	status, form := getBody(t, itinURL(base, id, fmt.Sprintf("/items/%d/edit", dining.ID)))
	if status != 200 {
		t.Fatal(status)
	}
	mustContain(t, form, `value="Tiffins"`, "CONF123", `hx-delete="/trips/`, "Delete", `name="kind" value="dining"`)
	resp, body := postBody(t, itinURL(base, id, fmt.Sprintf("/items/%d", dining.ID)), url.Values{
		"kind": {"dining"}, "day": {"2026-01-07"}, "title": {"Biergarten"}, "meal_slot": {"lunch"}, "booked": {"on"},
	})
	if resp.StatusCode != 200 || resp.Header.Get("HX-Trigger") != "itinerary-changed" {
		t.Fatalf("update: %d %q %s", resp.StatusCode, resp.Header.Get("HX-Trigger"), body)
	}
	got, _ = store.GetItineraryItem(context.Background(), id, dining.ID)
	if got.Title != "Biergarten" || got.Day.Format("2006-01-02") != "2026-01-07" || !got.Booked {
		t.Errorf("after update: %+v", got)
	}

	// Delete.
	req, _ := http.NewRequest(http.MethodDelete, itinURL(base, id, fmt.Sprintf("/items/%d", dining.ID)), nil)
	dresp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	dbody := readBody(t, dresp)
	if dresp.StatusCode != 200 || dresp.Header.Get("HX-Trigger") != "itinerary-changed" || !strings.Contains(dbody, `<aside id="panel"`) {
		t.Errorf("delete: %d %q %q", dresp.StatusCode, dresp.Header.Get("HX-Trigger"), dbody)
	}
	if _, err := store.GetItineraryItem(context.Background(), id, dining.ID); err == nil {
		t.Error("item still exists after delete")
	}
}

func TestItineraryCreate_SuccessClosesPanel(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	resp, body := postBody(t, itinURL(ts.URL, id, "/items"), url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"hi"}})
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	if strings.TrimSpace(body) != `<aside id="panel"></aside>` {
		t.Errorf("body = %q, want empty panel", body)
	}
}

func TestItineraryCreate_ValidationErrorRerendersFormWithInput(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)

	// Dining without a restaurant: store ValidationError.
	resp, body := postBody(t, itinURL(ts.URL, id, "/items"), url.Values{
		"kind": {"dining"}, "day": {"2026-01-06"}, "meal_slot": {"lunch"}, "party_size": {"6"},
		"confirmation": {"KEEPME"}, "notes": {"window seat <please>"}, "start": {"12:30"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("status %d, want 200 (existing inline-error convention; htmx does not swap 4xx)", resp.StatusCode)
	}
	if resp.Header.Get("HX-Trigger") != "" {
		t.Error("error response must not trigger a refresh")
	}
	mustContain(t, body, `class="err"`, "Enter the restaurant.", `value="2026-01-06"`, `value="6"`, "KEEPME",
		"window seat &lt;please&gt;", `value="12:30"`, `<aside id="panel" class="panel`)
	if items, _ := store.ListItineraryItems(context.Background(), id); len(items) != 0 {
		t.Error("invalid item was saved")
	}

	// Parse error (bad time) also re-renders with the message.
	_, body = postBody(t, itinURL(ts.URL, id, "/items"), url.Values{
		"kind": {"note"}, "day": {"2026-01-06"}, "title": {"keep this text"}, "start": {"9am"},
	})
	mustContain(t, body, "start time must look like", `value="keep this text"`)

	// Update error keeps the item.
	itemID, _ := store.AddItineraryItem(context.Background(), itinerary.Item{TripID: id, Kind: itinerary.KindNote, Day: dateParse(t, "2026-01-06"), Title: "orig"})
	_, body = postBody(t, itinURL(ts.URL, id, fmt.Sprintf("/items/%d", itemID)), url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {""}})
	mustContain(t, body, "Enter the note text.", fmt.Sprintf(`hx-post="/trips/%d/itinerary/items/%d"`, id, itemID))
}

func TestItineraryNewForm_FieldsFollowKind(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	ctx := context.Background()
	store.AddItineraryItem(ctx, itinerary.Item{TripID: id, Kind: itinerary.KindDining, Day: dateParse(t, "2026-01-06"), Title: "Le Cellier"})
	if _, err := store.AddStay(ctx, ledger.TripStay{TripID: id, Resort: "Polynesian Villas", RoomType: "Studio", CheckIn: dateParse(t, "2026-01-06"), CheckOut: dateParse(t, "2026-01-08"), Nights: 2, Points: 20}); err != nil {
		t.Fatal(err)
	}

	get := func(kind string) string {
		status, body := getBody(t, itinURL(ts.URL, id, "/items/new?day=2026-01-06&kind="+kind))
		if status != 200 {
			t.Fatalf("%s: status %d", kind, status)
		}
		mustContain(t, body, `<aside id="panel" class="panel`, `value="2026-01-06"`, `name="kind"`, "Close")
		return body
	}
	b := get("park")
	mustContain(t, b, "<optgroup", "Magic Kingdom", "Label (optional)", `name="park"`)
	mustNotContain(t, b, `name="party_size"`, `name="transport_mode"`, `name="meal_source"`)

	b = get("dining")
	mustContain(t, b, `name="party_size"`, `name="confirmation"`, `name="booked"`, `<datalist`, "Le Cellier", `name="meal_slot"`)
	mustNotContain(t, b, `name="transport_mode"`)

	b = get("meal")
	mustContain(t, b, `name="meal_source"`, "Cook in room", "Packed", "re making")

	b = get("lightning_lane")
	mustContain(t, b, `name="ll_pass"`, `name="booked"`, "Multi Pass")

	b = get("transport")
	mustContain(t, b, `name="transport_mode"`, `name="origin"`, `name="destination"`, "Polynesian Villas", "Magic Kingdom")

	b = get("note")
	mustContain(t, b, `name="title"`, `name="notes"`)
	mustNotContain(t, b, `name="park"`)

	// Kind switcher re-requests this endpoint preserving the day.
	mustContain(t, get("note"), fmt.Sprintf(`hx-get="/trips/%d/itinerary/items/new"`, id), `hx-include="[name='day'], [name='start'], [name='end'], [name='title'], [name='notes']"`)
}

func TestItineraryNewForm_KindSwitchKeepsSharedFields(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	q := url.Values{"day": {"2026-01-06"}, "kind": {"dining"}, "start": {"18:30"}, "end": {"19:45"},
		"title": {"Tiffins & Co"}, "notes": {"window seat"}}
	status, body := getBody(t, itinURL(ts.URL, id, "/items/new?"+q.Encode()))
	if status != 200 {
		t.Fatal(status)
	}
	mustContain(t, body, `value="18:30"`, `value="19:45"`, `value="Tiffins &amp; Co"`, "window seat", `value="2026-01-06"`)

	// Junk times are dropped rather than failing the switch.
	q.Set("start", "nonsense")
	status, body = getBody(t, itinURL(ts.URL, id, "/items/new?"+q.Encode()))
	if status != 200 {
		t.Fatalf("bad start: status %d", status)
	}
	mustNotContain(t, body, "nonsense")
	mustContain(t, body, `value="19:45"`)
}

func TestItineraryPage_ItemsCarryDataItemID(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"n"}})
	_, body := getBody(t, itinURL(ts.URL, id, "/days"))
	if n := strings.Count(body, "data-item-id="); n != 2 {
		t.Errorf("%d data-item-id attributes, want 2", n)
	}
}

func TestItineraryGrid_ParkHoppingAndPartialDays(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"MK"}, "start": {"09:00"}, "end": {"13:00"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"EP"}, "start": {"14:00"}, "end": {"21:30"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-07"}, "park": {"HS"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-08"}, "park": {"AK"}, "start": {"08:00"}, "end": {"12:00"}})

	_, body := getBody(t, itinURL(ts.URL, id, "/days"))
	mk, ep := strings.Index(body, "Magic Kingdom"), strings.Index(body, "EPCOT")
	if mk < 0 || ep < mk {
		t.Fatalf("park hop order wrong (mk %d, ep %d)", mk, ep)
	}
	mustContain(t, body, "it-hop-sep", "↓", "9:00 AM – 1:00 PM", "2:00 PM – 9:30 PM", "Hollywood Studios", "8:00 AM – 12:00 PM")
}

func TestItinerary_NotFoundAndBadParams(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	other := itinTrip(t, ts.URL)
	itemID, err := store.AddItineraryItem(context.Background(), itinerary.Item{TripID: other, Kind: itinerary.KindNote, Day: dateParse(t, "2026-01-06"), Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	note := url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"x"}}
	do := func(method, u string, v url.Values) int {
		var body io.Reader
		if v != nil {
			body = strings.NewReader(v.Encode())
		}
		req, _ := http.NewRequest(method, u, body)
		if v != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	cases := []struct {
		name, method, url string
		form              url.Values
		want              int
	}{
		{"page unknown trip", "GET", itinURL(ts.URL, 99999, ""), nil, 404},
		{"days unknown trip", "GET", itinURL(ts.URL, 99999, "/days"), nil, 404},
		{"events unknown trip", "GET", itinURL(ts.URL, 99999, "/events"), nil, 404},
		{"new unknown trip", "GET", itinURL(ts.URL, 99999, "/items/new?day=2026-01-06&kind=note"), nil, 404},
		{"create unknown trip", "POST", itinURL(ts.URL, 99999, "/items"), note, 404},
		{"edit unknown item", "GET", itinURL(ts.URL, id, "/items/99999/edit"), nil, 404},
		{"edit cross-trip item", "GET", itinURL(ts.URL, id, fmt.Sprintf("/items/%d/edit", itemID)), nil, 404},
		{"update cross-trip item", "POST", itinURL(ts.URL, id, fmt.Sprintf("/items/%d", itemID)), note, 404},
		{"delete cross-trip item", "DELETE", itinURL(ts.URL, id, fmt.Sprintf("/items/%d", itemID)), nil, 404},
		{"booked cross-trip item", "POST", itinURL(ts.URL, id, fmt.Sprintf("/items/%d/booked", itemID)), url.Values{"booked": {"true"}}, 404},
		{"new bad day", "GET", itinURL(ts.URL, id, "/items/new?day=nope&kind=note"), nil, 400},
		{"new missing day", "GET", itinURL(ts.URL, id, "/items/new?kind=note"), nil, 400},
		{"new bad kind", "GET", itinURL(ts.URL, id, "/items/new?day=2026-01-06&kind=bogus"), nil, 400},
		{"booked on a note", "POST", itinURL(ts.URL, id, "/items/1/booked"), url.Values{"booked": {"true"}}, 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := do(tc.method, tc.url, tc.form); got != tc.want {
				t.Errorf("status %d, want %d", got, tc.want)
			}
		})
	}
	// A note in the right trip cannot be toggled booked.
	nid, _ := store.AddItineraryItem(context.Background(), itinerary.Item{TripID: id, Kind: itinerary.KindNote, Day: dateParse(t, "2026-01-06"), Title: "n"})
	if got := do("POST", itinURL(ts.URL, id, fmt.Sprintf("/items/%d/booked", nid)), url.Values{"booked": {"true"}}); got != 400 {
		t.Errorf("booked on note: %d, want 400", got)
	}
}

func TestTripPage_LinksToItinerary(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	_, body := getBody(t, fmt.Sprintf("%s/trips/%d", ts.URL, id))
	mustContain(t, body, fmt.Sprintf(`href="/trips/%d/itinerary"`, id), "Itinerary")
}

// sseLines streams the lines of an SSE response on a channel.
func sseLines(resp *http.Response) <-chan string {
	ch := make(chan string, 64)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			ch <- sc.Text()
		}
	}()
	return ch
}

func waitLine(t *testing.T, ch <-chan string, want string, d time.Duration) bool {
	t.Helper()
	timeout := time.After(d)
	for {
		select {
		case l, ok := <-ch:
			if !ok {
				return false
			}
			if l == want {
				return true
			}
		case <-timeout:
			return false
		}
	}
}

func TestItineraryEvents_DeliversOnlyThisTripsMutations(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	a, b := itinTrip(t, ts.URL), itinTrip(t, ts.URL)

	resp, err := http.Get(itinURL(ts.URL, a, "/events"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type %q", ct)
	}
	if resp.Header.Get("Cache-Control") != "no-cache" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Errorf("headers: %v", resp.Header)
	}
	lines := sseLines(resp)
	if !waitLine(t, lines, ": connected", 2*time.Second) {
		t.Fatal("no initial connected comment")
	}

	// Mutation on another trip: nothing arrives.
	addItem(t, ts.URL, b, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"other"}})
	if waitLine(t, lines, "event: itinerary", 300*time.Millisecond) {
		t.Fatal("event delivered for a different trip")
	}

	// Mutation on this trip: event arrives.
	addItem(t, ts.URL, a, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"mine"}})
	if !waitLine(t, lines, "event: itinerary", 2*time.Second) {
		t.Fatal("no event after mutation")
	}
	if !waitLine(t, lines, "data: changed", time.Second) {
		t.Fatal("event had no data line")
	}
}

func TestItineraryEvents_HeartbeatSurvivesServerWriteTimeout(t *testing.T) {
	store := ledger.OpenTest(t)
	h := &handlers{store: store, hub: newHub(), sseHeartbeat: 25 * time.Millisecond}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /trips/{id}/itinerary/events", h.itineraryEvents)
	ts := httptest.NewUnstartedServer(mux)
	ts.Config.WriteTimeout = 150 * time.Millisecond
	ts.Config.ReadTimeout = 150 * time.Millisecond
	ts.Start()
	defer ts.Close()
	id, err := store.AddTrip(context.Background(), ledger.Trip{Name: "t", StartDate: dateParse(t, "2026-01-05"), EndDate: dateParse(t, "2026-01-09"), MinNights: 3})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(itinURL(ts.URL, id, "/events"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := sseLines(resp)
	if !waitLine(t, lines, ": connected", time.Second) {
		t.Fatal("no connected comment")
	}
	time.Sleep(400 * time.Millisecond) // well past WriteTimeout
	h.hub.publish(id)
	if !waitLine(t, lines, "event: itinerary", time.Second) {
		t.Fatal("stream died at the server write timeout")
	}
	// And pings were flowing.
	if !waitLine(t, lines, ": ping", time.Second) {
		t.Fatal("no heartbeat ping")
	}
}

func TestItineraryEvents_RequiresAuth(t *testing.T) {
	store := ledger.OpenTest(t)
	srv := httptest.NewServer(NewServer(Options{
		Charts: []*dvc.ResortChart{minimalChart()}, ConfigPath: t.TempDir() + "/config.json",
		Ledger: store, AuthSecret: "s3cret",
	}))
	defer srv.Close()
	id, err := store.AddTrip(context.Background(), ledger.Trip{Name: "t", StartDate: dateParse(t, "2026-01-05"), EndDate: dateParse(t, "2026-01-09"), MinNights: 3})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := noRedirectClient().Get(itinURL(srv.URL, id, "/events"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 || strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unauthenticated request got a stream: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

func TestTripList_LinksToItinerary(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	_, body := getBody(t, ts.URL+"/")
	mustContain(t, body, fmt.Sprintf(`href="/trips/%d/itinerary"`, id))
}

func TestItineraryItems_LightningLaneSummaryDropsKindPrefix(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"lightning_lane"}, "day": {"2026-01-06"}, "title": {"Space Mountain"}, "park": {"MK"}, "ll_pass": {"single"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"dining"}, "day": {"2026-01-06"}, "title": {"Tiffins"}, "meal_slot": {"dinner"}, "party_size": {"4"}, "confirmation": {"ABC123"}})
	for _, u := range []string{itinURL(ts.URL, id, "/days"), tvURL(ts.URL, id, "/days")} {
		_, body := getBody(t, u)
		mustContain(t, body, ">Space Mountain</span>", "Dinner · Tiffins")
		mustNotContain(t, body, "Lightning Lane · Space Mountain")
	}
}

func TestTV_ItemsShowDetailLine(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"dining"}, "day": {"2026-01-06"}, "title": {"Tiffins"}, "meal_slot": {"dinner"}, "party_size": {"4"}, "confirmation": {"ABC123"}})
	_, body := getBody(t, tvURL(ts.URL, id, "/days"))
	mustContain(t, body, `class="tv-detail"`, "Party of 4 · Conf. ABC123")
}

// twoParkDay seeds Jan 6 with AK 7:30-12:00 and a resort day 13:30-20:00, an
// untimed lunch at Tiffins (Park AK), and a note with no time or park.
func twoParkDay(t *testing.T, base string) int64 {
	t.Helper()
	id := itinTrip(t, base)
	addItem(t, base, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}, "start": {"07:30"}, "end": {"12:00"}})
	addItem(t, base, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"RESORT"}, "start": {"13:30"}, "end": {"20:00"}})
	addItem(t, base, id, url.Values{"kind": {"dining"}, "day": {"2026-01-06"}, "title": {"Tiffins"}, "meal_slot": {"lunch"}, "park": {"AK"}})
	addItem(t, base, id, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"Pack sunscreen"}})
	return id
}

func mustAppearInOrder(t *testing.T, body string, subs ...string) {
	t.Helper()
	pos := 0
	for _, s := range subs {
		i := strings.Index(body[pos:], s)
		if i < 0 {
			t.Fatalf("%q not found (in order) after offset %d", s, pos)
		}
		pos += i + len(s)
	}
}

func TestItineraryGrid_ItemsSitUnderTheirParkBlock(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := twoParkDay(t, ts.URL)
	_, body := getBody(t, itinURL(ts.URL, id, "/days"))
	mustAppearInOrder(t, body, "Animal Kingdom", "Tiffins", "↓", "Park hop", "Resort day", "Pack sunscreen")
	mustNotContain(t, body, "Full park day", "Partial day")
	if n := strings.Count(body, "Park hop"); n != 1 {
		t.Errorf("Park hop appears %d times, want 1", n)
	}
	mustContain(t, body, `hx-disinherit="hx-sync"`)
}

func TestItineraryGrid_DayLabels(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"Pack sunscreen"}})
	_, body := getBody(t, itinURL(ts.URL, id, "/days"))
	mustAppearInOrder(t, body, "Animal Kingdom", "Full park day", "Pack sunscreen")
	mustNotContain(t, body, "Park hop", "Partial day")

	id = itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}, "start": {"09:00"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"Pack sunscreen"}})
	_, body = getBody(t, itinURL(ts.URL, id, "/days"))
	mustAppearInOrder(t, body, "Animal Kingdom", "Partial day", "Pack sunscreen")
	mustNotContain(t, body, "Park hop", "Full park day")

	id = itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"Pack sunscreen"}})
	_, body = getBody(t, itinURL(ts.URL, id, "/days"))
	mustNotContain(t, body, "Park hop", "Full park day", "Partial day")
}

func TestItineraryGrid_SingleParkListsAllItemsAfterIt(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"Pack sunscreen"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}})
	_, body := getBody(t, itinURL(ts.URL, id, "/days"))
	mustAppearInOrder(t, body, "Animal Kingdom", "Pack sunscreen")
	if strings.Contains(body, "↓") {
		t.Error("single park day should have no hop arrow")
	}
}

func TestItinerary_PlaneAndBookedTransport(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)

	// The transport form offers plane, booked, confirmation and a flight label.
	_, form := getBody(t, itinURL(ts.URL, id, "/items/new?day=2026-01-05&kind=transport"))
	mustContain(t, form, `value="plane"`, `name="booked"`, `name="confirmation"`, `name="title"`)

	addItem(t, ts.URL, id, url.Values{
		"kind": {"transport"}, "day": {"2026-01-05"}, "transport_mode": {"plane"}, "origin": {"MCI"},
		"destination": {"MCO"}, "title": {"DL 1234"}, "start": {"08:00"}, "booked": {"on"}, "confirmation": {"ABC123"},
	})
	items, err := store.ListItineraryItems(context.Background(), id)
	if err != nil || len(items) != 1 {
		t.Fatalf("items %v %v", items, err)
	}
	if !items[0].Booked || items[0].Confirmation != "ABC123" || items[0].Title != "DL 1234" {
		t.Errorf("%+v", items[0])
	}
	_, days := getBody(t, itinURL(ts.URL, id, "/days"))
	mustContain(t, days, "Flight", "MCI → MCO", "DL 1234", "Conf. ABC123", "Booked")

	// Booked can be toggled from the grid for transport too.
	resp, _ := postBody(t, itinURL(ts.URL, id, fmt.Sprintf("/items/%d/booked", items[0].ID)), url.Values{"booked": {"false"}})
	if resp.StatusCode != 200 {
		t.Fatalf("toggle transport booked: %d", resp.StatusCode)
	}
	items, _ = store.ListItineraryItems(context.Background(), id)
	if items[0].Booked {
		t.Error("still booked")
	}
}
