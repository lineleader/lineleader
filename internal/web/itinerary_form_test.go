package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lineleader/lineleader/internal/itinerary"
)

func formRequest(v url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func tod(s string) *itinerary.TimeOfDay {
	t, err := itinerary.ParseTimeOfDay(s)
	if err != nil {
		panic(err)
	}
	return &t
}

func TestParseItineraryForm_PerKind(t *testing.T) {
	day := time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		form url.Values
		want itinerary.Item
	}{
		{"park", url.Values{"kind": {"park"}, "day": {"2026-01-07"}, "park": {"MK"}, "start": {"09:00"}, "end": {"17:30"}, "title": {" Rope drop "}, "notes": {"early"}},
			itinerary.Item{Kind: itinerary.KindPark, Day: day, Park: "MK", Start: tod("09:00"), End: tod("17:30"), Title: "Rope drop", Notes: "early"}},
		{"dining", url.Values{"kind": {"dining"}, "day": {"2026-01-07"}, "title": {"Be Our Guest"}, "meal_slot": {"dinner"}, "park": {"MK"}, "party_size": {"4"}, "booked": {"true"}, "confirmation": {"ABC"}, "start": {"18:00"}},
			itinerary.Item{Kind: itinerary.KindDining, Day: day, Title: "Be Our Guest", MealSlot: itinerary.MealDinner, Park: "MK", PartySize: 4, Booked: true, Confirmation: "ABC", Start: tod("18:00")}},
		{"meal", url.Values{"kind": {"meal"}, "day": {"2026-01-07"}, "meal_slot": {"breakfast"}, "meal_source": {"room"}, "title": {"Pancakes"}, "booked": {"true"}, "party_size": {"3"}},
			itinerary.Item{Kind: itinerary.KindMeal, Day: day, MealSlot: itinerary.MealBreakfast, MealSource: itinerary.MealSourceRoom, Title: "Pancakes"}},
		{"lightning_lane", url.Values{"kind": {"lightning_lane"}, "day": {"2026-01-07"}, "title": {"Space Mountain"}, "park": {"MK"}, "ll_pass": {"multi"}, "start": {"11:00"}, "end": {"12:00"}, "booked": {"on"}},
			itinerary.Item{Kind: itinerary.KindLightningLane, Day: day, Title: "Space Mountain", Park: "MK", LLPass: itinerary.LLPassMulti, Start: tod("11:00"), End: tod("12:00"), Booked: true}},
		{"transport", url.Values{"kind": {"transport"}, "day": {"2026-01-07"}, "transport_mode": {"bus"}, "origin": {"Resort"}, "destination": {"Magic Kingdom"}, "park": {"MK"}},
			itinerary.Item{Kind: itinerary.KindTransport, Day: day, TransportMode: itinerary.ModeBus, Origin: "Resort", Destination: "Magic Kingdom"}},
		{"note", url.Values{"kind": {"note"}, "day": {"2026-01-07"}, "title": {"Bring ponchos"}},
			itinerary.Item{Kind: itinerary.KindNote, Day: day, Title: "Bring ponchos"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseItineraryForm(formRequest(tc.form))
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got.Kind != tc.want.Kind || !got.Day.Equal(tc.want.Day) || got.Title != tc.want.Title ||
				got.Park != tc.want.Park || got.MealSlot != tc.want.MealSlot || got.MealSource != tc.want.MealSource ||
				got.LLPass != tc.want.LLPass || got.Booked != tc.want.Booked || got.Confirmation != tc.want.Confirmation ||
				got.PartySize != tc.want.PartySize || got.TransportMode != tc.want.TransportMode ||
				got.Origin != tc.want.Origin || got.Destination != tc.want.Destination || got.Notes != tc.want.Notes {
				t.Errorf("got %+v\nwant %+v", got, tc.want)
			}
			if (got.Start == nil) != (tc.want.Start == nil) || (got.Start != nil && *got.Start != *tc.want.Start) {
				t.Errorf("Start = %v, want %v", got.Start, tc.want.Start)
			}
			if (got.End == nil) != (tc.want.End == nil) || (got.End != nil && *got.End != *tc.want.End) {
				t.Errorf("End = %v, want %v", got.End, tc.want.End)
			}
		})
	}
}

func TestParseItineraryForm_Errors(t *testing.T) {
	base := func() url.Values {
		return url.Values{"kind": {"note"}, "day": {"2026-01-07"}, "title": {"x"}}
	}
	cases := []struct {
		name   string
		mutate func(url.Values)
		want   string
	}{
		{"missing day", func(v url.Values) { v.Del("day") }, "day"},
		{"bad day", func(v url.Values) { v.Set("day", "07/01/2026") }, "day"},
		{"bad start", func(v url.Values) { v.Set("start", "9am") }, "start time"},
		{"bad end", func(v url.Values) { v.Set("end", "25:99") }, "end time"},
		{"bad party size", func(v url.Values) { v.Set("party_size", "four") }, "party size"},
		{"unknown kind", func(v url.Values) { v.Set("kind", "bogus") }, "kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := base()
			tc.mutate(v)
			_, err := parseItineraryForm(formRequest(v))
			if err == nil {
				t.Fatal("want error")
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}
