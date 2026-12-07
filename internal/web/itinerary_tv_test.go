package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/lineleader/lineleader/internal/dvc"
	"github.com/lineleader/lineleader/internal/ledger"
)

func tvURL(base string, id int64, suffix string) string {
	return fmt.Sprintf("%s/trips/%d/tv%s", base, id, suffix)
}

func TestTVGrid(t *testing.T) {
	cases := []struct{ n, rows, cols int }{
		{0, 1, 1}, {1, 1, 1}, {5, 1, 5}, {7, 1, 7},
		{8, 2, 4}, {9, 2, 5}, {14, 2, 7},
		{15, 3, 5}, {16, 3, 6}, {21, 3, 7}, {30, 3, 10},
	}
	for _, c := range cases {
		rows, cols := tvGrid(c.n)
		if rows != c.rows || cols != c.cols {
			t.Errorf("tvGrid(%d) = %d,%d want %d,%d", c.n, rows, cols, c.rows, c.cols)
		}
	}
}

func TestTVPage_RendersReadOnlyWholeTrip(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"dining"}, "day": {"2026-01-06"}, "title": {"Tiffins"}, "meal_slot": {"dinner"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"meal"}, "day": {"2026-01-07"}, "meal_slot": {"breakfast"}, "meal_source": {"packed"}})

	status, body := getBody(t, tvURL(ts.URL, id, ""))
	if status != 200 {
		t.Fatalf("status %d", status)
	}
	mustContain(t, body, "Itin trip", "Tue, Jan 6", "Fri, Jan 9", "Animal Kingdom", "Tiffins", "Packed",
		"Not booked", `id="itinerary-tv-days"`, fmt.Sprintf(`hx-get="/trips/%d/tv/days"`, id),
		`hx-trigger="itinerary-changed from:body"`, fmt.Sprintf(`new EventSource('/trips/%d/itinerary/events')`, id),
		"wakeLock", "tv-flash", `class="tv"`, "--tv-days: 5", "--tv-rows: 1", "--tv-cols: 5")
	if n := strings.Count(body, `<section class="tv-day`); n != 5 {
		t.Errorf("%d day columns, want 5", n)
	}
	// Strip <script> then check nothing interactive is in the markup.
	markup := regexp.MustCompile(`(?s)<script.*?</script>`).ReplaceAllString(body, "")
	mustNotContain(t, markup, "<button", "<form", "<a ", "<input", "hx-post", "hx-delete", "site-nav")
}

func TestTVDays_IsFragmentOnly(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	status, body := getBody(t, tvURL(ts.URL, id, "/days"))
	if status != 200 {
		t.Fatal(status)
	}
	mustContain(t, body, `<div id="itinerary-tv-days"`)
	mustNotContain(t, body, "<html", "EventSource")
}

func TestTV_RevChangesOnUpdateAndBookedToggle(t *testing.T) {
	ts, store := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"dining"}, "day": {"2026-01-06"}, "title": {"Tiffins"}, "meal_slot": {"dinner"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}})
	items, err := store.ListItineraryItems(t.Context(), id)
	if err != nil || len(items) != 2 {
		t.Fatalf("items %d %v", len(items), err)
	}
	re := regexp.MustCompile(`data-item-id="(\d+)" data-rev="(\d+)"`)
	revs := func() map[string]string {
		_, body := getBody(t, tvURL(ts.URL, id, "/days"))
		m := map[string]string{}
		for _, g := range re.FindAllStringSubmatch(body, -1) {
			m[g[1]] = g[2]
		}
		return m
	}
	before := revs()
	if len(before) != 2 {
		t.Fatalf("want 2 items with id+rev, got %v", before)
	}
	for _, it := range items {
		if before[fmt.Sprint(it.ID)] == "" {
			t.Fatalf("item %d lacks rev: %v", it.ID, before)
		}
	}
	var dining, park int64
	for _, it := range items {
		if it.Kind == "dining" {
			dining = it.ID
		} else {
			park = it.ID
		}
	}
	postBody(t, itinURL(ts.URL, id, fmt.Sprintf("/items/%d/booked", dining)), url.Values{"booked": {"true"}})
	afterBook := revs()
	if afterBook[fmt.Sprint(dining)] == before[fmt.Sprint(dining)] {
		t.Error("dining rev did not change after booked toggle")
	}
	if afterBook[fmt.Sprint(park)] != before[fmt.Sprint(park)] {
		t.Error("park rev changed without an edit")
	}
	mustContain(t, func() string { _, b := getBody(t, tvURL(ts.URL, id, "/days")); return b }(), "Booked")
	postBody(t, itinURL(ts.URL, id, fmt.Sprintf("/items/%d", park)), url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"MK"}})
	if revs()[fmt.Sprint(park)] == afterBook[fmt.Sprint(park)] {
		t.Error("park rev did not change after update")
	}
}

func TestTV_HighlightsToday(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	today := time.Now()
	id := createTripViaForm(t, ts.URL, url.Values{
		"name": {"Now"}, "from": {today.AddDate(0, 0, -1).Format(dayLayout)},
		"to": {today.AddDate(0, 0, 1).Format(dayLayout)}, "min_nights": {"1"},
	})
	_, body := getBody(t, tvURL(ts.URL, id, ""))
	if n := strings.Count(body, "tv-today"); n != 1 {
		t.Errorf("tv-today appears %d times, want 1", n)
	}
	id2 := itinTrip(t, ts.URL)
	_, body = getBody(t, tvURL(ts.URL, id2, ""))
	mustNotContain(t, body, `tv-day tv-today`)
}

func TestTV_NotFoundAndAuth(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	for _, s := range []string{"", "/days"} {
		if status, _ := getBody(t, tvURL(ts.URL, 99999, s)); status != 404 {
			t.Errorf("unknown trip %q: %d want 404", s, status)
		}
	}

	store := ledger.OpenTest(t)
	srv := httptest.NewServer(NewServer(Options{
		Charts: []*dvc.ResortChart{minimalChart()}, ConfigPath: t.TempDir() + "/config.json",
		Ledger: store, AuthSecret: "s3cret",
	}))
	defer srv.Close()
	id, err := store.AddTrip(t.Context(), ledger.Trip{Name: "t", StartDate: dateParse(t, "2026-01-05"), EndDate: dateParse(t, "2026-01-09"), MinNights: 3})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"", "/days"} {
		resp, err := noRedirectClient().Get(tvURL(srv.URL, id, s))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Errorf("unauthenticated TV%s got 200", s)
		}
	}
}

func TestTV_ItemsSitUnderTheirParkBlock(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := twoParkDay(t, ts.URL)
	_, body := getBody(t, tvURL(ts.URL, id, "/days"))
	mustAppearInOrder(t, body, "Animal Kingdom", "Tiffins", "↓", "Park hop", "Resort day", "Pack sunscreen")
	mustNotContain(t, body, "Full park day", "Partial day")
	if n := strings.Count(body, "Park hop"); n != 1 {
		t.Errorf("Park hop appears %d times, want 1", n)
	}
	if n := strings.Count(body, "data-rev="); n != 4 {
		t.Errorf("%d data-rev attributes, want 4", n)
	}
}

func TestTV_DayLabels(t *testing.T) {
	ts, _ := newLedgerTestServer(t)
	defer ts.Close()
	id := itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"Pack sunscreen"}})
	_, body := getBody(t, tvURL(ts.URL, id, "/days"))
	mustAppearInOrder(t, body, "Animal Kingdom", "Full park day", "Pack sunscreen")
	mustNotContain(t, body, "Park hop", "Partial day")

	id = itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"park"}, "day": {"2026-01-06"}, "park": {"AK"}, "start": {"09:00"}})
	addItem(t, ts.URL, id, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"Pack sunscreen"}})
	_, body = getBody(t, tvURL(ts.URL, id, "/days"))
	mustAppearInOrder(t, body, "Animal Kingdom", "Partial day", "Pack sunscreen")
	mustNotContain(t, body, "Park hop", "Full park day")

	id = itinTrip(t, ts.URL)
	addItem(t, ts.URL, id, url.Values{"kind": {"note"}, "day": {"2026-01-06"}, "title": {"Pack sunscreen"}})
	_, body = getBody(t, tvURL(ts.URL, id, "/days"))
	mustNotContain(t, body, "Park hop", "Full park day", "Partial day")
}
