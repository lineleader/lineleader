package ledger

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lineleader/lineleader/internal/flight"
	"github.com/lineleader/lineleader/internal/itinerary"
	"github.com/lineleader/lineleader/internal/ledger/dbgen"
)

// ErrFlightOptionNotFound is returned when a flight option (or a price of
// it) does not exist for the given trip, including when it belongs to a
// different trip. Test with errors.Is.
var ErrFlightOptionNotFound = errors.New("flight option not found")

func requireFlightRow(n int64, err error) error {
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrFlightOptionNotFound
	}
	return nil
}

func prepareFlight(o flight.Option) (flight.Option, error) {
	o = o.Normalized()
	if err := o.Validate(); err != nil {
		return o, &ValidationError{Msg: err.Error()}
	}
	return o, nil
}

// inTx runs fn against a transactional copy of s, committing on success.
func (s *Store) inTx(ctx context.Context, fn func(ts *Store) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(s.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// insertFlightLegs inserts o's (normalized) legs and returns them with IDs.
func (s *Store) insertFlightLegs(ctx context.Context, optionID int64, o flight.Option) ([]flight.Leg, error) {
	legs := make([]flight.Leg, len(o.Legs))
	for i, l := range o.Legs {
		id, err := s.q.InsertFlightLeg(ctx, dbgen.InsertFlightLegParams{
			OptionID: optionID, Direction: string(l.Direction), Seq: int32(l.Seq),
			FlightNumber: l.FlightNumber, Origin: l.Origin, Destination: l.Destination,
			DepartAt: l.Depart, ArriveAt: l.Arrive,
		})
		if err != nil {
			return nil, err
		}
		l.ID = id
		legs[i] = l
	}
	return legs, nil
}

// CreateFlightOption normalizes and validates o, inserts it with its legs
// and returns the new id. Validation failures are *ValidationError.
// Purchase fields and prices on o are ignored.
func (s *Store) CreateFlightOption(ctx context.Context, o flight.Option) (int64, error) {
	o, err := prepareFlight(o)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.inTx(ctx, func(ts *Store) error {
		var err error
		id, err = ts.q.InsertFlightOption(ctx, dbgen.InsertFlightOptionParams{
			TripID: o.TripID, Airline: o.Airline, FareClass: string(o.FareClass), PartySize: int32(o.PartySize),
			Label: o.Label, BookingUrl: o.BookingURL, Notes: o.Notes,
		})
		if err != nil {
			return err
		}
		_, err = ts.insertFlightLegs(ctx, id, o)
		return err
	})
	return id, err
}

// UpdateFlightOption overwrites the option identified by (o.TripID, o.ID)
// and replaces its legs. Prices and purchase state are untouched. If the
// option is purchased and was added to the itinerary, its itinerary items
// are rebuilt from the new legs. Returns ErrFlightOptionNotFound or
// *ValidationError.
func (s *Store) UpdateFlightOption(ctx context.Context, o flight.Option) error {
	o, err := prepareFlight(o)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ts *Store) error {
		if err := requireFlightRow(ts.q.UpdateFlightOption(ctx, dbgen.UpdateFlightOptionParams{
			ID: o.ID, TripID: o.TripID, Airline: o.Airline, FareClass: string(o.FareClass),
			PartySize: int32(o.PartySize), Label: o.Label, BookingUrl: o.BookingURL, Notes: o.Notes,
		})); err != nil {
			return err
		}
		linked, err := ts.q.CountFlightOptionItems(ctx, o.ID)
		if err != nil {
			return err
		}
		if err := ts.q.DeleteFlightOptionItems(ctx, dbgen.DeleteFlightOptionItemsParams{TripID: o.TripID, OptionID: o.ID}); err != nil {
			return err
		}
		if err := ts.q.DeleteFlightLegs(ctx, o.ID); err != nil {
			return err
		}
		legs, err := ts.insertFlightLegs(ctx, o.ID, o)
		if err != nil {
			return err
		}
		if linked == 0 {
			return nil
		}
		cur, err := ts.GetFlightOption(ctx, o.TripID, o.ID)
		if err != nil {
			return err
		}
		o.Legs = legs
		return ts.addFlightItems(ctx, o.TripID, o.Airline, cur.Confirmation, legs)
	})
}

// DeleteFlightOption removes an option with its legs, prices and any
// itinerary items created by purchasing it.
func (s *Store) DeleteFlightOption(ctx context.Context, tripID, id int64) error {
	return s.inTx(ctx, func(ts *Store) error {
		if err := ts.q.DeleteFlightOptionItems(ctx, dbgen.DeleteFlightOptionItemsParams{TripID: tripID, OptionID: id}); err != nil {
			return err
		}
		return requireFlightRow(ts.q.DeleteFlightOption(ctx, dbgen.DeleteFlightOptionParams{ID: id, TripID: tripID}))
	})
}

func optionFromRow(r dbgen.FlightOption) flight.Option {
	o := flight.Option{
		ID: r.ID, TripID: r.TripID, Airline: r.Airline, FareClass: flight.FareClass(r.FareClass),
		PartySize: int(r.PartySize), Label: r.Label, BookingURL: r.BookingUrl, Notes: r.Notes,
		Confirmation: r.Confirmation, UpdatedAt: r.UpdatedAt,
	}
	if r.PurchasedAt.Valid {
		t := r.PurchasedAt.Time
		o.PurchasedAt = &t
	}
	if r.PaidCents.Valid {
		c := r.PaidCents.Int64
		o.PaidCents = &c
	}
	return o
}

// GetFlightOption returns one option with its legs and price history, or
// ErrFlightOptionNotFound.
func (s *Store) GetFlightOption(ctx context.Context, tripID, id int64) (flight.Option, error) {
	row, err := s.q.GetFlightOption(ctx, dbgen.GetFlightOptionParams{ID: id, TripID: tripID})
	if errors.Is(err, sql.ErrNoRows) {
		return flight.Option{}, ErrFlightOptionNotFound
	}
	if err != nil {
		return flight.Option{}, err
	}
	all, err := s.ListFlightOptions(ctx, tripID)
	if err != nil {
		return flight.Option{}, err
	}
	for _, o := range all {
		if o.ID == row.ID {
			return o, nil
		}
	}
	return flight.Option{}, ErrFlightOptionNotFound
}

// ListFlightOptions returns every option of tripID (oldest first) with legs
// (outbound first, by seq) and the full price history ordered by
// observed_at.
func (s *Store) ListFlightOptions(ctx context.Context, tripID int64) ([]flight.Option, error) {
	rows, err := s.q.ListFlightOptions(ctx, tripID)
	if err != nil {
		return nil, err
	}
	legRows, err := s.q.ListFlightLegsByTrip(ctx, tripID)
	if err != nil {
		return nil, err
	}
	priceRows, err := s.q.ListFlightPricesByTrip(ctx, tripID)
	if err != nil {
		return nil, err
	}
	out := make([]flight.Option, len(rows))
	idx := map[int64]int{}
	for i, r := range rows {
		out[i] = optionFromRow(dbgen.FlightOption(r))
		idx[r.ID] = i
	}
	for _, l := range legRows {
		i := idx[l.OptionID]
		out[i].Legs = append(out[i].Legs, flight.Leg{
			ID: l.ID, Direction: flight.Direction(l.Direction), Seq: int(l.Seq), FlightNumber: l.FlightNumber,
			Origin: l.Origin, Destination: l.Destination, Depart: l.DepartAt, Arrive: l.ArriveAt,
		})
	}
	for _, p := range priceRows {
		i := idx[p.OptionID]
		out[i].Prices = append(out[i].Prices, flight.Price{ID: p.ID, ObservedAt: p.ObservedAt, TotalCents: p.TotalCents})
	}
	return out, nil
}

// RecordFlightPrice appends a price observation (party total) to an option
// of tripID and returns the new price id.
func (s *Store) RecordFlightPrice(ctx context.Context, tripID, optionID int64, observedAt time.Time, total Cents) (int64, error) {
	if total < 0 {
		return 0, &ValidationError{Msg: "The price can't be negative."}
	}
	if observedAt.IsZero() {
		observedAt = time.Now()
	}
	id, err := s.q.InsertFlightPrice(ctx, dbgen.InsertFlightPriceParams{
		OptionID: optionID, TripID: tripID, ObservedAt: observedAt, TotalCents: int64(total),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrFlightOptionNotFound
	}
	return id, err
}

// DeleteFlightPrice removes one price observation from an option of tripID.
func (s *Store) DeleteFlightPrice(ctx context.Context, tripID, optionID, priceID int64) error {
	return requireFlightRow(s.q.DeleteFlightPrice(ctx, dbgen.DeleteFlightPriceParams{ID: priceID, OptionID: optionID, TripID: tripID}))
}

// addFlightItems creates one booked itinerary transport item per leg (on
// its departure day) and links it to the leg.
func (s *Store) addFlightItems(ctx context.Context, tripID int64, airline, confirmation string, legs []flight.Leg) error {
	for _, l := range legs {
		title := l.FlightNumber
		if title == "" {
			title = airline
		}
		dep := l.Depart
		day := time.Date(dep.Year(), dep.Month(), dep.Day(), 0, 0, 0, 0, time.UTC)
		start := itinerary.TimeOfDay(dep.Hour()*60 + dep.Minute())
		it := itinerary.Item{
			TripID: tripID, Day: day, Kind: itinerary.KindTransport, Start: &start, Title: title,
			TransportMode: itinerary.ModePlane, Origin: l.Origin, Destination: l.Destination,
			Booked: true, Confirmation: confirmation,
		}
		// The itinerary cannot represent an end time on another day.
		if a := l.Arrive; a.Year() == dep.Year() && a.YearDay() == dep.YearDay() {
			end := itinerary.TimeOfDay(a.Hour()*60 + a.Minute())
			it.End = &end
		}
		itemID, err := s.AddItineraryItem(ctx, it)
		if err != nil {
			return err
		}
		if err := s.q.InsertFlightLegItem(ctx, dbgen.InsertFlightLegItemParams{LegID: l.ID, ItemID: itemID}); err != nil {
			return err
		}
	}
	return nil
}

// PurchaseFlightOption marks an option bought for paid, with an optional
// confirmation. At most one option per trip can be purchased; a second
// attempt returns *ValidationError. With addToItinerary it also creates a
// booked itinerary transport item (mode plane) for each leg. All in one
// transaction.
func (s *Store) PurchaseFlightOption(ctx context.Context, tripID, id int64, paid Cents, confirmation string, addToItinerary bool) error {
	if paid < 0 {
		return &ValidationError{Msg: "The paid amount can't be negative."}
	}
	return s.inTx(ctx, func(ts *Store) error {
		opt, err := ts.GetFlightOption(ctx, tripID, id)
		if err != nil {
			return err
		}
		if opt.Purchased() {
			return &ValidationError{Msg: "This flight is already purchased."}
		}
		err = requireFlightRow(ts.q.SetFlightPurchase(ctx, dbgen.SetFlightPurchaseParams{
			ID: id, TripID: tripID, PurchasedAt: sql.NullTime{Time: time.Now(), Valid: true},
			PaidCents: sql.NullInt64{Int64: int64(paid), Valid: true}, Confirmation: confirmation,
		}))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return &ValidationError{Msg: "Another flight is already purchased for this trip."}
		}
		if err != nil {
			return err
		}
		if !addToItinerary {
			return nil
		}
		return ts.addFlightItems(ctx, tripID, opt.Airline, confirmation, opt.Legs)
	})
}

// UnpurchaseFlightOption clears the purchase fields and deletes the
// itinerary items created when it was purchased.
func (s *Store) UnpurchaseFlightOption(ctx context.Context, tripID, id int64) error {
	return s.inTx(ctx, func(ts *Store) error {
		if err := ts.q.DeleteFlightOptionItems(ctx, dbgen.DeleteFlightOptionItemsParams{TripID: tripID, OptionID: id}); err != nil {
			return err
		}
		return requireFlightRow(ts.q.ClearFlightPurchase(ctx, dbgen.ClearFlightPurchaseParams{ID: id, TripID: tripID}))
	})
}
