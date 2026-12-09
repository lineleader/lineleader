package ledger

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lineleader/lineleader/internal/flight"
	"github.com/lineleader/lineleader/internal/itinerary"
)

func dt(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func sampleOption(t *testing.T, trip int64) flight.Option {
	return flight.Option{
		TripID: trip, Airline: "Delta", FareClass: flight.FareMain, PartySize: 4, Label: "Direct",
		Legs: []flight.Leg{
			{Direction: flight.DirOut, FlightNumber: "DL 1234", Origin: "ATL", Destination: "MCO", Depart: dt(t, "2026-06-02 08:00"), Arrive: dt(t, "2026-06-02 09:45")},
			{Direction: flight.DirReturn, FlightNumber: "DL 99", Origin: "MCO", Destination: "ATL", Depart: dt(t, "2026-06-09 18:00"), Arrive: dt(t, "2026-06-09 19:40")},
		},
	}
}

func TestFlightOptionRoundTripAndUpdate(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	trip := itinTrip(t, s, "A")
	other := itinTrip(t, s, "B")

	id, err := s.CreateFlightOption(ctx, sampleOption(t, trip))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetFlightOption(ctx, trip, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Airline != "Delta" || got.PartySize != 4 || len(got.Legs) != 2 || got.Legs[0].Direction != flight.DirOut ||
		got.Legs[1].Origin != "MCO" || !got.Legs[0].Depart.Equal(dt(t, "2026-06-02 08:00")) || got.Purchased() {
		t.Fatalf("got %+v", got)
	}
	if _, err := s.GetFlightOption(ctx, other, id); !errors.Is(err, ErrFlightOptionNotFound) {
		t.Errorf("cross-trip get err = %v", err)
	}

	upd := sampleOption(t, trip)
	upd.ID = id
	upd.Airline = "United"
	upd.Legs = upd.Legs[:1]
	if err := s.UpdateFlightOption(ctx, upd); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetFlightOption(ctx, trip, id)
	if got.Airline != "United" || len(got.Legs) != 1 {
		t.Errorf("after update %+v", got)
	}
	upd.TripID = other
	if err := s.UpdateFlightOption(ctx, upd); !errors.Is(err, ErrFlightOptionNotFound) {
		t.Errorf("cross-trip update err = %v", err)
	}

	bad := sampleOption(t, trip)
	bad.Airline = ""
	var ve *ValidationError
	if _, err := s.CreateFlightOption(ctx, bad); !errors.As(err, &ve) {
		t.Errorf("want ValidationError, got %v", err)
	}

	if err := s.DeleteFlightOption(ctx, other, id); !errors.Is(err, ErrFlightOptionNotFound) {
		t.Errorf("cross-trip delete err = %v", err)
	}
	if err := s.DeleteFlightOption(ctx, trip, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetFlightOption(ctx, trip, id); !errors.Is(err, ErrFlightOptionNotFound) {
		t.Errorf("after delete err = %v", err)
	}
}

func TestFlightPrices(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	trip := itinTrip(t, s, "A")
	other := itinTrip(t, s, "B")
	id, _ := s.CreateFlightOption(ctx, sampleOption(t, trip))
	id2, _ := s.CreateFlightOption(ctx, sampleOption(t, trip))

	// Insert out of order; list returns by observed_at.
	p2, err := s.RecordFlightPrice(ctx, trip, id, dt(t, "2026-01-02 00:00"), 95000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordFlightPrice(ctx, trip, id, dt(t, "2026-01-01 00:00"), 100000); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordFlightPrice(ctx, trip, id2, dt(t, "2026-01-01 00:00"), 70000); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordFlightPrice(ctx, other, id, dt(t, "2026-01-03 00:00"), 1); !errors.Is(err, ErrFlightOptionNotFound) {
		t.Errorf("cross-trip record err = %v", err)
	}
	if _, err := s.RecordFlightPrice(ctx, trip, id, dt(t, "2026-01-03 00:00"), -5); err == nil {
		t.Error("negative price accepted")
	}

	opts, err := s.ListFlightOptions(ctx, trip)
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) != 2 || opts[0].ID != id || len(opts[0].Legs) != 2 || len(opts[0].Prices) != 2 ||
		opts[0].Prices[0].TotalCents != 100000 || opts[0].Prices[1].TotalCents != 95000 || len(opts[1].Prices) != 1 {
		t.Fatalf("opts = %+v", opts)
	}
	if c, _ := opts[0].ChangeSincePrevious(); c != -5000 {
		t.Errorf("change = %d", c)
	}

	if err := s.DeleteFlightPrice(ctx, other, id, p2); !errors.Is(err, ErrFlightOptionNotFound) {
		t.Errorf("cross-trip delete price err = %v", err)
	}
	if err := s.DeleteFlightPrice(ctx, trip, id2, p2); !errors.Is(err, ErrFlightOptionNotFound) {
		t.Errorf("wrong-option delete price err = %v", err)
	}
	if err := s.DeleteFlightPrice(ctx, trip, id, p2); err != nil {
		t.Fatal(err)
	}
	opts, _ = s.ListFlightOptions(ctx, trip)
	if len(opts[0].Prices) != 1 {
		t.Errorf("prices after delete = %d", len(opts[0].Prices))
	}
}

func TestFlightPurchaseToItineraryAndUnpurchase(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	trip := itinTrip(t, s, "A")
	id, _ := s.CreateFlightOption(ctx, sampleOption(t, trip))
	id2, _ := s.CreateFlightOption(ctx, sampleOption(t, trip))

	if err := s.PurchaseFlightOption(ctx, trip, id, 123456, "ABC123", true); err != nil {
		t.Fatal(err)
	}
	o, _ := s.GetFlightOption(ctx, trip, id)
	if !o.Purchased() || o.PaidCents == nil || *o.PaidCents != 123456 || o.Confirmation != "ABC123" {
		t.Fatalf("purchase fields %+v", o)
	}
	items, _ := s.ListItineraryItems(ctx, trip)
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	it := items[0]
	if it.Kind != itinerary.KindTransport || it.TransportMode != itinerary.ModePlane || it.Title != "DL 1234" ||
		!it.Booked || it.Confirmation != "ABC123" || it.Origin != "ATL" || it.Destination != "MCO" ||
		!it.Day.Equal(date(t, "2026-06-02")) || it.Start == nil || it.Start.String() != "08:00" || it.End == nil || it.End.String() != "09:45" {
		t.Errorf("item = %+v", it)
	}

	// A second purchase in the same trip is refused and leaves no items.
	var ve *ValidationError
	if err := s.PurchaseFlightOption(ctx, trip, id2, 1, "", true); !errors.As(err, &ve) {
		t.Errorf("second purchase err = %v", err)
	}
	if items, _ := s.ListItineraryItems(ctx, trip); len(items) != 2 {
		t.Errorf("items after refused purchase = %d", len(items))
	}

	// Editing a purchased option's legs keeps the itinerary in sync.
	upd := sampleOption(t, trip)
	upd.ID = id
	upd.Legs = upd.Legs[:1]
	upd.Legs[0].FlightNumber = "DL 555"
	if err := s.UpdateFlightOption(ctx, upd); err != nil {
		t.Fatal(err)
	}
	items, _ = s.ListItineraryItems(ctx, trip)
	if len(items) != 1 || items[0].Title != "DL 555" {
		t.Errorf("items after edit = %+v", items)
	}

	if err := s.UnpurchaseFlightOption(ctx, trip, id); err != nil {
		t.Fatal(err)
	}
	o, _ = s.GetFlightOption(ctx, trip, id)
	if o.Purchased() || o.PaidCents != nil || o.Confirmation != "" {
		t.Errorf("after unpurchase %+v", o)
	}
	if items, _ := s.ListItineraryItems(ctx, trip); len(items) != 0 {
		t.Errorf("items after unpurchase = %d", len(items))
	}

	// Purchase without itinerary; another purchase is now allowed.
	if err := s.PurchaseFlightOption(ctx, trip, id2, 5000, "", false); err != nil {
		t.Fatal(err)
	}
	if items, _ := s.ListItineraryItems(ctx, trip); len(items) != 0 {
		t.Errorf("items = %d, want 0", len(items))
	}
	// Deleting a purchased option removes its itinerary items too.
	if err := s.UnpurchaseFlightOption(ctx, trip, id2); err != nil {
		t.Fatal(err)
	}
	if err := s.PurchaseFlightOption(ctx, trip, id, 5000, "X", true); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteFlightOption(ctx, trip, id); err != nil {
		t.Fatal(err)
	}
	if items, _ := s.ListItineraryItems(ctx, trip); len(items) != 0 {
		t.Errorf("items after delete = %d", len(items))
	}
	if err := s.PurchaseFlightOption(ctx, trip+999, id2, 1, "", false); !errors.Is(err, ErrFlightOptionNotFound) {
		t.Errorf("cross-trip purchase err = %v", err)
	}
	if err := s.PurchaseFlightOption(ctx, trip, id2, -1, "", false); !errors.As(err, &ve) {
		t.Errorf("negative paid err = %v", err)
	}
}
