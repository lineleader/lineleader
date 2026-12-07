package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lineleader/lineleader/internal/itinerary"
)

const dayLayout = "2006-01-02"

// parseItineraryForm turns a submitted item form into an itinerary.Item
// (without ID/TripID; the handler sets those). On success the item is
// Normalized, so fields that do not apply to its kind are already cleared.
// On error the returned item holds whatever parsed cleanly, un-normalized, so
// the handler can re-render the form with the user's input. Errors are
// user-facing. Per-kind validation (required fields) is left to the store.
func parseItineraryForm(r *http.Request) (itinerary.Item, error) {
	if err := r.ParseForm(); err != nil {
		return itinerary.Item{}, errors.New("Could not read the form.")
	}
	f := r.PostForm
	it := itinerary.Item{
		Kind:          itinerary.Kind(f.Get("kind")),
		Title:         f.Get("title"),
		Park:          f.Get("park"),
		MealSlot:      itinerary.MealSlot(f.Get("meal_slot")),
		MealSource:    itinerary.MealSource(f.Get("meal_source")),
		LLPass:        itinerary.LLPass(f.Get("ll_pass")),
		Confirmation:  f.Get("confirmation"),
		TransportMode: itinerary.TransportMode(f.Get("transport_mode")),
		Origin:        f.Get("origin"),
		Destination:   f.Get("destination"),
		Notes:         f.Get("notes"),
	}
	switch strings.ToLower(f.Get("booked")) {
	case "on", "true", "1":
		it.Booked = true
	}
	var firstErr error
	fail := func(msg string) {
		if firstErr == nil {
			firstErr = errors.New(msg)
		}
	}
	if !it.Kind.Valid() {
		fail("Choose a valid kind of item.")
	}
	if d := strings.TrimSpace(f.Get("day")); d == "" {
		fail("Choose a day.")
	} else if day, err := time.Parse(dayLayout, d); err != nil {
		fail("The day must be a date like 2026-01-07.")
	} else {
		it.Day = day
	}
	parseTime := func(field, label string) *itinerary.TimeOfDay {
		s := strings.TrimSpace(f.Get(field))
		if s == "" {
			return nil
		}
		t, err := itinerary.ParseTimeOfDay(s)
		if err != nil {
			fail("The " + label + " time must look like 14:30.")
			return nil
		}
		return &t
	}
	it.Start = parseTime("start", "start")
	it.End = parseTime("end", "end")
	if s := strings.TrimSpace(f.Get("party_size")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			fail("Party size must be a whole number.")
		} else {
			it.PartySize = n
		}
	}
	if firstErr != nil {
		return it, firstErr
	}
	return it.Normalized(), nil
}
