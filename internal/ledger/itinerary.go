package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lineleader/lineleader/internal/itinerary"
	"github.com/lineleader/lineleader/internal/ledger/dbgen"
)

// ErrItineraryItemNotFound is returned when an item id does not exist for
// the given trip (including when it belongs to a different trip). Test with
// errors.Is.
var ErrItineraryItemNotFound = errors.New("itinerary item not found")

// ValidationError wraps an itinerary validation failure. Its Error() is the
// user-facing message, safe to show as-is; detect it with errors.As.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// prepareItem normalizes and validates it, returning a *ValidationError on
// failure.
func prepareItem(it itinerary.Item) (itinerary.Item, error) {
	it = it.Normalized()
	if err := it.Validate(); err != nil {
		return it, &ValidationError{Msg: err.Error()}
	}
	return it, nil
}

func nullTime(t *itinerary.TimeOfDay) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: t.String(), Valid: true}
}

func timePtr(s string) (*itinerary.TimeOfDay, error) {
	if s == "" {
		return nil, nil
	}
	t, err := itinerary.ParseTimeOfDay(s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func itemFromRow(r dbgen.GetItineraryItemRow) (itinerary.Item, error) {
	start, err := timePtr(r.StartText)
	if err != nil {
		return itinerary.Item{}, fmt.Errorf("itinerary item %d: start_time: %w", r.ID, err)
	}
	end, err := timePtr(r.EndText)
	if err != nil {
		return itinerary.Item{}, fmt.Errorf("itinerary item %d: end_time: %w", r.ID, err)
	}
	return itinerary.Item{
		ID: r.ID, TripID: r.TripID, Day: r.Day, Kind: itinerary.Kind(r.Kind),
		Start: start, End: end, Title: r.Title, Park: r.Park,
		MealSlot: itinerary.MealSlot(r.MealSlot), MealSource: itinerary.MealSource(r.MealSource),
		LLPass: itinerary.LLPass(r.LlPass), Booked: r.Booked, Confirmation: r.Confirmation,
		PartySize: int(r.PartySize), TransportMode: itinerary.TransportMode(r.TransportMode),
		Origin: r.Origin, Destination: r.Destination, Notes: r.Notes, UpdatedAt: r.UpdatedAt,
	}, nil
}

// requireRow maps a zero rows-affected result to ErrItineraryItemNotFound.
func requireRow(n int64, err error) error {
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrItineraryItemNotFound
	}
	return nil
}

// AddItineraryItem normalizes and validates it, inserts it and returns the
// new id. Validation failures are returned as *ValidationError.
func (s *Store) AddItineraryItem(ctx context.Context, it itinerary.Item) (int64, error) {
	it, err := prepareItem(it)
	if err != nil {
		return 0, err
	}
	return s.q.InsertItineraryItem(ctx, dbgen.InsertItineraryItemParams{
		TripID: it.TripID, Day: it.Day, Kind: string(it.Kind),
		StartTime: nullTime(it.Start), EndTime: nullTime(it.End),
		Title: it.Title, Park: it.Park, MealSlot: string(it.MealSlot), MealSource: string(it.MealSource),
		LlPass: string(it.LLPass), Booked: it.Booked, Confirmation: it.Confirmation,
		PartySize: int32(it.PartySize), TransportMode: string(it.TransportMode),
		Origin: it.Origin, Destination: it.Destination, Notes: it.Notes,
	})
}

// UpdateItineraryItem overwrites the item identified by (it.TripID, it.ID),
// bumping updated_at. Returns ErrItineraryItemNotFound if no such item
// exists in that trip, or *ValidationError if it is invalid.
func (s *Store) UpdateItineraryItem(ctx context.Context, it itinerary.Item) error {
	it, err := prepareItem(it)
	if err != nil {
		return err
	}
	return requireRow(s.q.UpdateItineraryItem(ctx, dbgen.UpdateItineraryItemParams{
		ID: it.ID, TripID: it.TripID, Day: it.Day, Kind: string(it.Kind),
		StartTime: nullTime(it.Start), EndTime: nullTime(it.End),
		Title: it.Title, Park: it.Park, MealSlot: string(it.MealSlot), MealSource: string(it.MealSource),
		LlPass: string(it.LLPass), Booked: it.Booked, Confirmation: it.Confirmation,
		PartySize: int32(it.PartySize), TransportMode: string(it.TransportMode),
		Origin: it.Origin, Destination: it.Destination, Notes: it.Notes,
	}))
}

// SetItineraryItemBooked flips the booked flag, bumping updated_at.
func (s *Store) SetItineraryItemBooked(ctx context.Context, tripID, id int64, booked bool) error {
	return requireRow(s.q.SetItineraryItemBooked(ctx, dbgen.SetItineraryItemBookedParams{ID: id, TripID: tripID, Booked: booked}))
}

// DeleteItineraryItem removes an item, or returns ErrItineraryItemNotFound.
func (s *Store) DeleteItineraryItem(ctx context.Context, tripID, id int64) error {
	return requireRow(s.q.DeleteItineraryItem(ctx, dbgen.DeleteItineraryItemParams{ID: id, TripID: tripID}))
}

// GetItineraryItem returns one item, or ErrItineraryItemNotFound.
func (s *Store) GetItineraryItem(ctx context.Context, tripID, id int64) (itinerary.Item, error) {
	row, err := s.q.GetItineraryItem(ctx, dbgen.GetItineraryItemParams{ID: id, TripID: tripID})
	if errors.Is(err, sql.ErrNoRows) {
		return itinerary.Item{}, ErrItineraryItemNotFound
	}
	if err != nil {
		return itinerary.Item{}, err
	}
	return itemFromRow(row)
}

// ListItineraryItems returns every item of tripID, sorted with
// itinerary.SortItems.
func (s *Store) ListItineraryItems(ctx context.Context, tripID int64) ([]itinerary.Item, error) {
	rows, err := s.q.ListItineraryItems(ctx, tripID)
	if err != nil {
		return nil, err
	}
	var out []itinerary.Item
	for _, r := range rows {
		it, err := itemFromRow(dbgen.GetItineraryItemRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	itinerary.SortItems(out)
	return out, nil
}

// ItineraryTitles returns the distinct non-empty titles used for kind across
// all trips, alphabetically — feeds autocomplete datalists.
func (s *Store) ItineraryTitles(ctx context.Context, kind itinerary.Kind) ([]string, error) {
	return s.q.ListItineraryTitles(ctx, string(kind))
}
