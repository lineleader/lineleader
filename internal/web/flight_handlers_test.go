package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lineleader/lineleader/internal/flight"
	"github.com/lineleader/lineleader/internal/ledger"
)

func flightURL(base string, tripID int64, suffix string) string {
	return fmt.Sprintf("%s/trips/%d/flights%s", base, tripID, suffix)
}

// seedFlight stores an option with one outbound and one return leg and an
// optional first price (dollars; 0 = none).
func seedFlight(t *testing.T, store *ledger.Store, tripID int64, airline string, party int, depHour int, dollars int64) int64 {
	t.Helper()
	ctx := context.Background()
	d := func(day, hour int) time.Time { return time.Date(2027, 1, day, hour, 0, 0, 0, time.UTC) }
	id, err := store.CreateFlightOption(ctx, flight.Option{
		TripID: tripID, Airline: airline, FareClass: flight.FareMain, PartySize: party,
		Legs: []flight.Leg{
			{Direction: flight.DirOut, FlightNumber: "XX1", Origin: "MCI", Destination: "MCO", Depart: d(5, depHour), Arrive: d(5, depHour+3)},
			{Direction: flight.DirReturn, FlightNumber: "XX2", Origin: "MCO", Destination: "MCI", Depart: d(12, 15), Arrive: d(12, 18)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if dollars > 0 {
		if _, err := store.RecordFlightPrice(ctx, tripID, id, time.Time{}, ledger.Cents(dollars*100)); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func flightFormValues(airline string) url.Values {
	return url.Values{
		"airline": {airline}, "fare_class": {"main"}, "party_size": {"2"}, "price": {"640"},
		"leg_dir":    {"out", "return"},
		"leg_flight": {"DL1", "DL2"},
		"leg_origin": {"MCI", "MCO"}, "leg_dest": {"MCO", "MCI"},
		"leg_depart_date": {"2027-01-05", "2027-01-12"}, "leg_depart_time": {"08:00", "15:00"},
		"leg_arrive_date": {"2027-01-05", "2027-01-12"}, "leg_arrive_time": {"11:00", "18:00"},
	}
}

func TestFlightsPage_EmptyAndLinks(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)

	status, body := getBody(t, flightURL(ts.URL, id, ""))
	if status != 200 {
		t.Fatal(status)
	}
	mustContain(t, body, fmt.Sprintf(`href="/trips/%d"`, id), "Itin trip", `id="panel"`,
		fmt.Sprintf(`hx-get="/trips/%d/flights/new"`, id), "No flight options yet")

	_, trip := getBody(t, fmt.Sprintf("%s/trips/%d", ts.URL, id))
	mustContain(t, trip, fmt.Sprintf(`href="/trips/%d/flights"`, id))

	if status, _ := getBody(t, flightURL(ts.URL, 99999, "")); status != 404 {
		t.Errorf("unknown trip: %d", status)
	}
}

func TestFlightsPage_TableAndSort(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	seedFlight(t, store, id, "Zeta Air", 2, 6, 900)   // dearest, earliest
	seedFlight(t, store, id, "Alpha Air", 2, 10, 500) // cheapest, later

	order := func(q string) []string {
		_, body := getBody(t, flightURL(ts.URL, id, q))
		z, a := strings.Index(body, "Zeta Air"), strings.Index(body, "Alpha Air")
		if z < 0 || a < 0 {
			t.Fatalf("missing airlines in body\n%s", body)
		}
		if z < a {
			return []string{"Zeta", "Alpha"}
		}
		return []string{"Alpha", "Zeta"}
	}
	if got := order(""); got[0] != "Alpha" {
		t.Errorf("default sort should be price: %v", got)
	}
	if got := order("?sort=departure"); got[0] != "Zeta" {
		t.Errorf("departure sort: %v", got)
	}
	if got := order("?sort=bogus"); got[0] != "Alpha" {
		t.Errorf("bogus sort falls back to price: %v", got)
	}
	_, body := getBody(t, flightURL(ts.URL, id, ""))
	mustContain(t, body, "$500.00", "$250.00", "Tue Jan 5", "nonstop", "3h", "MCI → MCO", "Main", "<svg", "just now")
}

func TestFlightCreate_AndValidation(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)

	resp, _ := postBody(t, flightURL(ts.URL, id, ""), flightFormValues("Delta"))
	if resp.StatusCode != 200 || resp.Header.Get("HX-Trigger") != "flights-changed" {
		t.Fatalf("create: %d %q", resp.StatusCode, resp.Header.Get("HX-Trigger"))
	}
	opts, _ := store.ListFlightOptions(context.Background(), id)
	if len(opts) != 1 || opts[0].Airline != "Delta" || len(opts[0].Legs) != 2 || len(opts[0].Prices) != 1 || opts[0].Prices[0].TotalCents != 64000 {
		t.Fatalf("stored: %+v", opts)
	}

	// Validation error keeps typed values and stores nothing.
	bad := flightFormValues("Spirit")
	bad["leg_origin"] = []string{"XX", "MCO"}
	bad.Set("label", "cheap one")
	resp, body := postBody(t, flightURL(ts.URL, id, ""), bad)
	if resp.StatusCode != 200 || resp.Header.Get("HX-Trigger") != "" {
		t.Fatalf("bad create: %d trigger %q", resp.StatusCode, resp.Header.Get("HX-Trigger"))
	}
	mustContain(t, body, "airport codes", `value="Spirit"`, `value="cheap one"`, `value="XX"`, `value="2027-01-05"`, `value="08:00"`)
	if opts, _ := store.ListFlightOptions(context.Background(), id); len(opts) != 1 {
		t.Errorf("invalid option stored: %d", len(opts))
	}
	// Bad party size too.
	bad = flightFormValues("Spirit")
	bad.Set("party_size", "lots")
	_, body = postBody(t, flightURL(ts.URL, id, ""), bad)
	mustContain(t, body, "Party size must be a whole number", `value="lots"`)
}

func TestFlightNewForm_DefaultsPartyFromPreviousOption(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	_, body := getBody(t, flightURL(ts.URL, id, "/new"))
	mustContain(t, body, `name="party_size"`, `value="1"`, "Outbound", "Return", "Add connection")
	seedFlight(t, store, id, "Delta", 4, 8, 0)
	_, body = getBody(t, flightURL(ts.URL, id, "/new"))
	mustContain(t, body, `name="party_size" min="1" max="99" value="4"`)

	status, frag := getBody(t, flightURL(ts.URL, id, "/legs/new?dir=return"))
	if status != 200 {
		t.Fatal(status)
	}
	mustContain(t, frag, `name="leg_dir" value="return"`, `name="leg_depart_date"`, `name="leg_depart_time"`, `name="leg_arrive_date"`, `name="leg_arrive_time"`)
	mustNotContain(t, frag, "<html")
}

func TestFlightEditUpdateDelete(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	oid := seedFlight(t, store, id, "Delta", 2, 8, 500)

	_, body := getBody(t, flightURL(ts.URL, id, fmt.Sprintf("/%d/edit", oid)))
	mustContain(t, body, `value="Delta"`, `value="2027-01-05"`, `value="08:00"`, `value="XX1"`)
	mustNotContain(t, body, `name="price"`) // initial price is create-only

	v := flightFormValues("Delta Updated")
	resp, _ := postBody(t, flightURL(ts.URL, id, fmt.Sprintf("/%d", oid)), v)
	if resp.StatusCode != 200 || resp.Header.Get("HX-Trigger") != "flights-changed" {
		t.Fatalf("update: %d", resp.StatusCode)
	}
	o, _ := store.GetFlightOption(context.Background(), id, oid)
	if o.Airline != "Delta Updated" || len(o.Prices) != 1 {
		t.Errorf("update should keep the old price only: %+v", o)
	}
	if resp, _ := postBody(t, flightURL(ts.URL, id, "/99999"), v); resp.StatusCode != 404 {
		t.Errorf("update unknown: %d", resp.StatusCode)
	}

	if r := deleteReq(t, flightURL(ts.URL, id, fmt.Sprintf("/%d", oid))); r.StatusCode != 200 || r.Header.Get("HX-Trigger") != "flights-changed" {
		t.Errorf("delete: %d", r.StatusCode)
	}
	if opts, _ := store.ListFlightOptions(context.Background(), id); len(opts) != 0 {
		t.Error("not deleted")
	}
}

func TestFlightRecordPrice(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	oid := seedFlight(t, store, id, "Delta", 2, 8, 500)
	pu := flightURL(ts.URL, id, fmt.Sprintf("/%d/prices", oid))

	// Quick path: returns the refreshed table with the change badge.
	resp, body := postBody(t, pu, url.Values{"price": {"450.50"}, "sort": {"price"}})
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	mustContain(t, body, `id="flights-table"`, "$450.50", "▼ $49.50")
	mustNotContain(t, body, "<html")

	// Rise is flagged up.
	_, body = postBody(t, pu, url.Values{"price": {"$1,000"}})
	mustContain(t, body, "▲ $549.50", "fl-change up")

	// Bad input: nothing recorded, message shown.
	_, body = postBody(t, pu, url.Values{"price": {"cheap"}})
	mustContain(t, body, "dollar amount")
	o, _ := store.GetFlightOption(context.Background(), id, oid)
	if len(o.Prices) != 3 {
		t.Errorf("prices %d, want 3", len(o.Prices))
	}

	// Explicit observed date from the detail view.
	_, _ = postBody(t, pu, url.Values{"price": {"400"}, "observed": {"2026-12-01"}, "from": {"panel"}})
	o, _ = store.GetFlightOption(context.Background(), id, oid)
	if first, _ := o.First(); first.ObservedAt.Format("2006-01-02") != "2026-12-01" {
		t.Errorf("observed date not honored: %v", first.ObservedAt)
	}

	if resp, _ := postBody(t, flightURL(ts.URL, id, "/99999/prices"), url.Values{"price": {"1"}}); resp.StatusCode != 404 {
		t.Errorf("unknown option: %d", resp.StatusCode)
	}
}

func TestFlightDetailAndDeletePrice(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	oid := seedFlight(t, store, id, "Delta", 2, 8, 500)
	pid, _ := store.RecordFlightPrice(context.Background(), id, oid, time.Time{}, 61000)
	base := flightURL(ts.URL, id, fmt.Sprintf("/%d", oid))

	_, body := getBody(t, base)
	mustContain(t, body, "Price history", "$500.00", "$610.00", `hx-delete="`+fmt.Sprintf("/trips/%d/flights/%d/prices/%d", id, oid, pid)+`"`,
		`value="610.00"`, "Mark purchased", "Add to itinerary")

	r := deleteReq(t, fmt.Sprintf("%s/prices/%d", base, pid))
	if r.StatusCode != 200 || r.Header.Get("HX-Trigger") != "flights-changed" {
		t.Fatalf("delete price: %d", r.StatusCode)
	}
	o, _ := store.GetFlightOption(context.Background(), id, oid)
	if len(o.Prices) != 1 {
		t.Errorf("prices %d", len(o.Prices))
	}
	if r := deleteReq(t, fmt.Sprintf("%s/prices/%d", base, 99999)); r.StatusCode != 404 {
		t.Errorf("unknown price: %d", r.StatusCode)
	}
}

func TestFlightPurchase_ItinerarySyncAndUnpurchase(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	ctx := context.Background()
	id := itinTrip(t, ts.URL)
	oid := seedFlight(t, store, id, "Delta", 2, 8, 500)
	other := seedFlight(t, store, id, "Spirit", 2, 9, 300)
	base := flightURL(ts.URL, id, fmt.Sprintf("/%d", oid))

	events, err := http.Get(itinURL(ts.URL, id, "/events"))
	if err != nil {
		t.Fatal(err)
	}
	defer events.Body.Close()
	lines := sseLines(events)
	if !waitLine(t, lines, ": connected", 2*time.Second) {
		t.Fatal("no stream")
	}

	// Bad amount re-renders the detail with an error, nothing purchased.
	_, body := postBody(t, base+"/purchase", url.Values{"paid": {"lots"}, "confirmation": {"ABC123"}, "add_to_itinerary": {"on"}})
	mustContain(t, body, "dollar amount", `value="ABC123"`)
	if o, _ := store.GetFlightOption(ctx, id, oid); o.Purchased() {
		t.Fatal("purchased despite bad amount")
	}

	resp, _ := postBody(t, base+"/purchase", url.Values{"paid": {"512.25"}, "confirmation": {"ABC123"}, "add_to_itinerary": {"on"}})
	if resp.StatusCode != 200 || resp.Header.Get("HX-Trigger") != "flights-changed" {
		t.Fatalf("purchase: %d %q", resp.StatusCode, resp.Header.Get("HX-Trigger"))
	}
	if !waitLine(t, lines, "event: itinerary", 2*time.Second) {
		t.Fatal("itinerary subscribers were not notified")
	}
	o, _ := store.GetFlightOption(ctx, id, oid)
	if !o.Purchased() || *o.PaidCents != 51225 || o.Confirmation != "ABC123" {
		t.Fatalf("%+v", o)
	}
	_, itin := getBody(t, itinURL(ts.URL, id, "/days"))
	mustContain(t, itin, "XX1", "XX2", "MCI → MCO", "Conf. ABC123")

	// Page: purchased marked, others dimmed.
	_, page := getBody(t, flightURL(ts.URL, id, ""))
	mustContain(t, page, "Purchased", "$512.25", "fl-dimmed")
	// A second purchase is refused with a message.
	_, body = postBody(t, flightURL(ts.URL, id, fmt.Sprintf("/%d/purchase", other)), url.Values{"paid": {"300"}})
	mustContain(t, body, "already purchased")

	// Unpurchase removes the items again and notifies.
	for waitLine(t, lines, "event: itinerary", 50*time.Millisecond) {
	}
	resp, _ = postBody(t, base+"/unpurchase", nil)
	if resp.StatusCode != 200 || resp.Header.Get("HX-Trigger") != "flights-changed" {
		t.Fatalf("unpurchase: %d", resp.StatusCode)
	}
	if !waitLine(t, lines, "event: itinerary", 2*time.Second) {
		t.Fatal("no notify on unpurchase")
	}
	_, itin = getBody(t, itinURL(ts.URL, id, "/days"))
	mustNotContain(t, itin, "XX1")
}

func TestFlightPurchase_WithoutItinerary(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	oid := seedFlight(t, store, id, "Delta", 2, 8, 500)
	postBody(t, flightURL(ts.URL, id, fmt.Sprintf("/%d/purchase", oid)), url.Values{"paid": {"500"}})
	items, _ := store.ListItineraryItems(context.Background(), id)
	if len(items) != 0 {
		t.Errorf("items added without the checkbox: %d", len(items))
	}
}

func TestTripPage_FlightsSummary(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	tripPage := func() string {
		_, b := getBody(t, fmt.Sprintf("%s/trips/%d", ts.URL, id))
		return b
	}
	mustNotContain(t, tripPage(), "Flights:")
	oid := seedFlight(t, store, id, "Delta", 2, 8, 500)
	seedFlight(t, store, id, "Spirit", 2, 9, 300)
	mustContain(t, tripPage(), "Flights: from $300.00 (latest)")
	if err := store.PurchaseFlightOption(context.Background(), id, oid, 51225, "", false); err != nil {
		t.Fatal(err)
	}
	mustContain(t, tripPage(), "Flights: Delta $512.25 paid")
}

func TestFlightForms_PrefillTripDates(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL) // 2026-01-05 .. 2026-01-09

	_, body := getBody(t, flightURL(ts.URL, id, "/new"))
	mustContain(t, body,
		`name="leg_depart_date" value="2026-01-05"`, `name="leg_arrive_date" value="2026-01-05"`,
		`name="leg_depart_date" value="2026-01-09"`, `name="leg_arrive_date" value="2026-01-09"`)

	_, frag := getBody(t, flightURL(ts.URL, id, "/legs/new?dir=return"))
	mustContain(t, frag, `name="leg_depart_date" value="2026-01-09"`)
	_, frag = getBody(t, flightURL(ts.URL, id, "/legs/new?dir=out"))
	mustContain(t, frag, `name="leg_depart_date" value="2026-01-05"`)

	// Edit keeps stored values; a one-way option's blank return row is prefilled.
	oid := seedFlight(t, store, id, "Delta", 2, 8, 0)
	_, body = getBody(t, flightURL(ts.URL, id, fmt.Sprintf("/%d/edit", oid)))
	mustContain(t, body, `name="leg_depart_date" value="2027-01-05"`)
	mustNotContain(t, body, `value="2026-01-05"`)
}

func TestFlightEditForm_OneWayReturnRowPrefilled(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	oid, err := store.CreateFlightOption(context.Background(), flight.Option{
		TripID: id, Airline: "Delta", PartySize: 1,
		Legs: []flight.Leg{{Direction: flight.DirOut, Origin: "MCI", Destination: "MCO",
			Depart: time.Date(2027, 1, 5, 8, 0, 0, 0, time.UTC), Arrive: time.Date(2027, 1, 5, 11, 0, 0, 0, time.UTC)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, body := getBody(t, flightURL(ts.URL, id, fmt.Sprintf("/%d/edit", oid)))
	mustContain(t, body, `name="leg_depart_date" value="2026-01-09"`)
}

func TestFlightsTable_DateMismatchHighlighted(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL) // trip is Jan 2026; seeded flights are Jan 2027
	seedFlight(t, store, id, "Delta", 2, 8, 500)
	_, body := getBody(t, flightURL(ts.URL, id, ""))
	mustContain(t, body, `fl-date fl-date-off`, `title="Trip starts Mon Jan 5"`, `title="Trip ends Fri Jan 9"`)
}
