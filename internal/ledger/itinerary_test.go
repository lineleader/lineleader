package ledger

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/lineleader/lineleader/internal/itinerary"
)

func itinTrip(t *testing.T, s *Store, name string) int64 {
	t.Helper()
	id, err := s.AddTrip(context.Background(), Trip{
		Name: name, StartDate: date(t, "2026-06-01"), EndDate: date(t, "2026-06-10"), MinNights: 1,
	})
	if err != nil {
		t.Fatalf("AddTrip: %v", err)
	}
	return id
}

func todp(t *testing.T, s string) *itinerary.TimeOfDay {
	t.Helper()
	v, err := itinerary.ParseTimeOfDay(s)
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

func TestItineraryRoundTripAllKinds(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	trip := itinTrip(t, s, "A")
	day := date(t, "2026-06-02")

	items := []itinerary.Item{
		{Kind: itinerary.KindPark, Day: day, Park: "MK", Notes: "rope drop"},
		{Kind: itinerary.KindPark, Day: day, Park: "EP", Start: todp(t, "14:30"), End: todp(t, "21:00")},
		{Kind: itinerary.KindDining, Day: day, Title: "'Ohana", MealSlot: itinerary.MealDinner, Park: "MK", Booked: true, Confirmation: "C1", PartySize: 4, Start: todp(t, "18:05")},
		{Kind: itinerary.KindMeal, Day: day, MealSlot: itinerary.MealBreakfast, MealSource: itinerary.MealSourceRoom, Title: "Pancakes"},
		{Kind: itinerary.KindLightningLane, Day: day, Title: "Space Mountain", LLPass: itinerary.LLPassSingle, Park: "MK", Booked: true, Start: todp(t, "00:00")},
		{Kind: itinerary.KindTransport, Day: day, TransportMode: itinerary.ModeBus, Origin: "Riviera", Destination: "EPCOT"},
		{Kind: itinerary.KindNote, Day: day, Title: "Bring ponchos"},
	}
	for i := range items {
		items[i].TripID = trip
		id, err := s.AddItineraryItem(ctx, items[i])
		if err != nil {
			t.Fatalf("add %s: %v", items[i].Kind, err)
		}
		items[i].ID = id
		got, err := s.GetItineraryItem(ctx, trip, id)
		if err != nil {
			t.Fatalf("get %s: %v", items[i].Kind, err)
		}
		if got.UpdatedAt.IsZero() {
			t.Errorf("%s: UpdatedAt zero", items[i].Kind)
		}
		got.UpdatedAt = time.Time{}
		want := items[i]
		if !got.Day.Equal(want.Day) {
			t.Errorf("%s: day %v want %v", want.Kind, got.Day, want.Day)
		}
		got.Day, want.Day = time.Time{}, time.Time{}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v want %+v", want.Kind, got, want)
		}
	}

	list, err := s.ListItineraryItems(ctx, trip)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(items) {
		t.Fatalf("list len %d", len(list))
	}
	// sorted: untimed park (MK) first, then the 00:00 LL.
	if list[0].Park != "MK" || list[0].Kind != itinerary.KindPark || list[1].Kind != itinerary.KindLightningLane {
		t.Errorf("not sorted: %v %v", list[0].Summary(), list[1].Summary())
	}
}

func TestItineraryValidationRejected(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	trip := itinTrip(t, s, "A")
	_, err := s.AddItineraryItem(ctx, itinerary.Item{TripID: trip, Kind: itinerary.KindDining, Day: date(t, "2026-06-02")})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Error() != "Enter the restaurant." {
		t.Fatalf("err = %v", err)
	}
	// Normalized: whitespace-only title is rejected, stray fields cleared.
	id, err := s.AddItineraryItem(ctx, itinerary.Item{TripID: trip, Kind: itinerary.KindNote, Day: date(t, "2026-06-02"), Title: " x ", Booked: true})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetItineraryItem(ctx, trip, id)
	if got.Title != "x" || got.Booked {
		t.Errorf("got %+v", got)
	}
	// Update validates too.
	got.Title = ""
	if err := s.UpdateItineraryItem(ctx, got); !errors.As(err, &ve) {
		t.Errorf("update err = %v", err)
	}
}

func TestItineraryUpdateScopingAndBump(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	a, b := itinTrip(t, s, "A"), itinTrip(t, s, "B")
	id, err := s.AddItineraryItem(ctx, itinerary.Item{TripID: a, Kind: itinerary.KindNote, Day: date(t, "2026-06-02"), Title: "one"})
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := s.GetItineraryItem(ctx, a, id)

	// Other trip cannot touch it.
	wrong := orig
	wrong.TripID = b
	wrong.Title = "hijack"
	if err := s.UpdateItineraryItem(ctx, wrong); !errors.Is(err, ErrItineraryItemNotFound) {
		t.Errorf("update cross-trip err = %v", err)
	}
	if err := s.SetItineraryItemBooked(ctx, b, id, true); !errors.Is(err, ErrItineraryItemNotFound) {
		t.Errorf("book cross-trip err = %v", err)
	}
	if err := s.DeleteItineraryItem(ctx, b, id); !errors.Is(err, ErrItineraryItemNotFound) {
		t.Errorf("delete cross-trip err = %v", err)
	}
	if _, err := s.GetItineraryItem(ctx, b, id); !errors.Is(err, ErrItineraryItemNotFound) {
		t.Errorf("get cross-trip err = %v", err)
	}

	upd := orig
	upd.Title = "two"
	upd.Start, upd.End = todp(t, "09:00"), todp(t, "10:00")
	if err := s.UpdateItineraryItem(ctx, upd); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetItineraryItem(ctx, a, id)
	if got.Title != "two" || got.Start == nil || *got.End != *todp(t, "10:00") {
		t.Errorf("got %+v", got)
	}
	if !got.UpdatedAt.After(orig.UpdatedAt) {
		t.Error("updated_at not bumped by update")
	}

	// Clear times again.
	upd.Start, upd.End = nil, nil
	if err := s.UpdateItineraryItem(ctx, upd); err != nil {
		t.Fatal(err)
	}
	got2, _ := s.GetItineraryItem(ctx, a, id)
	if got2.Start != nil || got2.End != nil {
		t.Errorf("times not cleared: %+v", got2)
	}

	// Booked toggle on a dining item bumps updated_at.
	did, _ := s.AddItineraryItem(ctx, itinerary.Item{TripID: a, Kind: itinerary.KindDining, Day: date(t, "2026-06-02"), Title: "X"})
	before, _ := s.GetItineraryItem(ctx, a, did)
	if err := s.SetItineraryItemBooked(ctx, a, did, true); err != nil {
		t.Fatal(err)
	}
	after, _ := s.GetItineraryItem(ctx, a, did)
	if !after.Booked || !after.UpdatedAt.After(before.UpdatedAt) {
		t.Errorf("booked toggle: %+v", after)
	}

	if err := s.DeleteItineraryItem(ctx, a, id); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteItineraryItem(ctx, a, id); !errors.Is(err, ErrItineraryItemNotFound) {
		t.Errorf("second delete err = %v", err)
	}
}

func TestItineraryCascadeOnTripDelete(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	trip := itinTrip(t, s, "A")
	if _, err := s.AddItineraryItem(ctx, itinerary.Item{TripID: trip, Kind: itinerary.KindNote, Day: date(t, "2026-06-02"), Title: "n"}); err != nil {
		t.Fatal(err)
	}
	if err := s.q.DeleteTrip(ctx, trip); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListItineraryItems(ctx, trip)
	if err != nil || len(list) != 0 {
		t.Errorf("list = %v, %v", list, err)
	}
}

func TestItineraryTitles(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	a, b := itinTrip(t, s, "A"), itinTrip(t, s, "B")
	day := date(t, "2026-06-02")
	for _, it := range []itinerary.Item{
		{TripID: a, Kind: itinerary.KindDining, Day: day, Title: "Topolino's"},
		{TripID: b, Kind: itinerary.KindDining, Day: day, Title: "'Ohana"},
		{TripID: b, Kind: itinerary.KindDining, Day: day, Title: "'Ohana"},
		{TripID: b, Kind: itinerary.KindLightningLane, Day: day, Title: "Space Mountain"},
		{TripID: b, Kind: itinerary.KindMeal, Day: day, MealSlot: itinerary.MealLunch, MealSource: itinerary.MealSourcePacked},
	} {
		if _, err := s.AddItineraryItem(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ItineraryTitles(ctx, itinerary.KindDining)
	if err != nil || !reflect.DeepEqual(got, []string{"'Ohana", "Topolino's"}) {
		t.Errorf("dining titles = %v, %v", got, err)
	}
	got, _ = s.ItineraryTitles(ctx, itinerary.KindMeal)
	if len(got) != 0 {
		t.Errorf("meal titles = %v", got)
	}
}
