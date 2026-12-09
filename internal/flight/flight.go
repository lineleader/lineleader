// Package flight models flight options a trip is shopping for: the legs of
// each candidate itinerary, its price history over time, and the comparison
// math (latest/previous/lowest price, stops, duration, sorting). It is pure
// domain logic with no database or web dependencies; internal/ledger
// persists Options and internal/web renders them. Money is plain int64 cents
// (this package cannot import internal/ledger, which imports it).
//
// Leg times are local wall-clock at each airport, stored as time.Time values
// whose zone is ignored (use UTC). Durations are therefore the naive
// wall-clock difference and are off by the time-zone offset when a direction
// crosses zones.
package flight

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Direction is which way a leg travels.
type Direction string

const (
	DirOut    Direction = "out"
	DirReturn Direction = "return"
)

// Directions returns both directions in display order.
func Directions() []Direction { return []Direction{DirOut, DirReturn} }

func (d Direction) Label() string {
	switch d {
	case DirOut:
		return "Outbound"
	case DirReturn:
		return "Return"
	}
	return string(d)
}

// Valid reports whether d is a known direction.
func (d Direction) Valid() bool { return d == DirOut || d == DirReturn }

// FareClass is the cabin/fare tier. "" means unset.
type FareClass string

const (
	FareBasic    FareClass = "basic"
	FareMain     FareClass = "main"
	FareComfort  FareClass = "comfort"
	FareBusiness FareClass = "business"
	FareFirst    FareClass = "first"
	FarePremium  FareClass = "premium"
)

// FareClasses returns the non-empty classes in display order.
func FareClasses() []FareClass {
	return []FareClass{FareBasic, FareMain, FareComfort, FarePremium, FareBusiness, FareFirst}
}

func (f FareClass) Label() string {
	switch f {
	case FareBasic:
		return "Basic"
	case FareMain:
		return "Main"
	case FareComfort:
		return "Comfort"
	case FarePremium:
		return "Premium"
	case FareBusiness:
		return "Business"
	case FareFirst:
		return "First"
	}
	return string(f)
}

// Valid reports whether f is "" or a known class.
func (f FareClass) Valid() bool {
	if f == "" {
		return true
	}
	for _, v := range FareClasses() {
		if f == v {
			return true
		}
	}
	return false
}

// Leg is one flight segment.
type Leg struct {
	ID           int64
	Direction    Direction
	Seq          int // 1-based within a direction
	FlightNumber string
	Origin       string // IATA airport code
	Destination  string
	Depart       time.Time // local wall-clock at Origin
	Arrive       time.Time // local wall-clock at Destination
}

// Price is one observation of an option's party-total price.
type Price struct {
	ID         int64
	ObservedAt time.Time
	TotalCents int64
}

// Option is one candidate itinerary for a trip.
type Option struct {
	ID, TripID   int64
	Airline      string
	FareClass    FareClass
	PartySize    int
	Label        string
	Notes        string
	BookingURL   string
	Legs         []Leg
	Prices       []Price
	PurchasedAt  *time.Time
	PaidCents    *int64
	Confirmation string
	UpdatedAt    time.Time
}

// Purchased reports whether the option has been marked bought.
func (o Option) Purchased() bool { return o.PurchasedAt != nil }

var airportRe = regexp.MustCompile(`^[A-Z]{3}$`)

// Normalized trims strings, uppercases airport codes and flight numbers,
// groups legs by direction (outbound first, keeping input order within a
// direction) and renumbers Seq. Legs and Prices are copied, not aliased.
func (o Option) Normalized() Option {
	o.Airline = strings.TrimSpace(o.Airline)
	o.Label = strings.TrimSpace(o.Label)
	o.Notes = strings.TrimSpace(o.Notes)
	o.BookingURL = strings.TrimSpace(o.BookingURL)
	o.Confirmation = strings.TrimSpace(o.Confirmation)
	o.FareClass = FareClass(strings.ToLower(strings.TrimSpace(string(o.FareClass))))
	legs := make([]Leg, len(o.Legs))
	for i, l := range o.Legs {
		l.Direction = Direction(strings.ToLower(strings.TrimSpace(string(l.Direction))))
		l.FlightNumber = strings.ToUpper(strings.TrimSpace(l.FlightNumber))
		l.Origin = strings.ToUpper(strings.TrimSpace(l.Origin))
		l.Destination = strings.ToUpper(strings.TrimSpace(l.Destination))
		legs[i] = l
	}
	rank := func(d Direction) int {
		if d == DirReturn {
			return 1
		}
		return 0
	}
	sort.SliceStable(legs, func(i, j int) bool { return rank(legs[i].Direction) < rank(legs[j].Direction) })
	seq := map[Direction]int{}
	for i := range legs {
		seq[legs[i].Direction]++
		legs[i].Seq = seq[legs[i].Direction]
	}
	o.Legs = legs
	o.Prices = append([]Price(nil), o.Prices...)
	return o
}

// Validate checks the option, returning a user-facing error. Call it on a
// Normalized option.
func (o Option) Validate() error {
	if o.Airline == "" {
		return errors.New("Enter the airline.")
	}
	if o.PartySize < 1 {
		return errors.New("Party size must be at least 1.")
	}
	if !o.FareClass.Valid() {
		return fmt.Errorf("Unknown fare class %q.", string(o.FareClass))
	}
	if o.PaidCents != nil && *o.PaidCents < 0 {
		return errors.New("The paid amount can't be negative.")
	}
	if len(o.Legs) == 0 {
		return errors.New("Add at least one leg.")
	}
	var prev *Leg
	for i := range o.Legs {
		l := &o.Legs[i]
		if !l.Direction.Valid() {
			return fmt.Errorf("Leg %d: choose a valid direction.", i+1)
		}
		if len(l.FlightNumber) > 12 {
			return fmt.Errorf("Leg %d: flight number is too long.", i+1)
		}
		if !airportRe.MatchString(l.Origin) || !airportRe.MatchString(l.Destination) {
			return fmt.Errorf("Leg %d: enter 3-letter airport codes.", i+1)
		}
		if l.Depart.IsZero() || l.Arrive.IsZero() {
			return fmt.Errorf("Leg %d: enter departure and arrival times.", i+1)
		}
		if !l.Arrive.After(l.Depart) {
			return fmt.Errorf("Leg %d: must arrive after it departs.", i+1)
		}
		if prev != nil && prev.Direction == l.Direction && l.Depart.Before(prev.Arrive) {
			return fmt.Errorf("Leg %d: legs must be in chronological order.", i+1)
		}
		prev = l
	}
	return nil
}

func (o Option) dirLegs(d Direction) []Leg {
	var out []Leg
	for _, l := range o.Legs {
		if l.Direction == d {
			out = append(out, l)
		}
	}
	return out
}

// Stops is the number of connections in direction d (legs - 1, min 0).
func (o Option) Stops(d Direction) int {
	if n := len(o.dirLegs(d)); n > 0 {
		return n - 1
	}
	return 0
}

// Duration is the time from the first leg's departure to the last leg's
// arrival in direction d. ok is false if the option has no leg that way.
// Naive wall-clock difference: see the package comment.
func (o Option) Duration(d Direction) (time.Duration, bool) {
	legs := o.dirLegs(d)
	if len(legs) == 0 {
		return 0, false
	}
	return legs[len(legs)-1].Arrive.Sub(legs[0].Depart), true
}

// TotalDuration sums Duration over both directions; ok is false if the
// option has no legs.
func (o Option) TotalDuration() (time.Duration, bool) {
	var total time.Duration
	found := false
	for _, d := range Directions() {
		if v, ok := o.Duration(d); ok {
			total += v
			found = true
		}
	}
	return total, found
}

// Departure is the first outbound departure (or the earliest leg departure
// if there is no outbound leg); zero if the option has no legs.
func (o Option) Departure() time.Time {
	legs := o.dirLegs(DirOut)
	if len(legs) == 0 {
		legs = o.Legs
	}
	var first time.Time
	for _, l := range legs {
		if first.IsZero() || l.Depart.Before(first) {
			first = l.Depart
		}
	}
	return first
}

// chronological returns the prices oldest first (ties by ID), without
// mutating o.
func (o Option) chronological() []Price {
	ps := append([]Price(nil), o.Prices...)
	sort.SliceStable(ps, func(i, j int) bool {
		if !ps[i].ObservedAt.Equal(ps[j].ObservedAt) {
			return ps[i].ObservedAt.Before(ps[j].ObservedAt)
		}
		return ps[i].ID < ps[j].ID
	})
	return ps
}

// First is the oldest observation.
func (o Option) First() (Price, bool) {
	ps := o.chronological()
	if len(ps) == 0 {
		return Price{}, false
	}
	return ps[0], true
}

// Latest is the newest observation.
func (o Option) Latest() (Price, bool) {
	ps := o.chronological()
	if len(ps) == 0 {
		return Price{}, false
	}
	return ps[len(ps)-1], true
}

// Previous is the observation just before Latest.
func (o Option) Previous() (Price, bool) {
	ps := o.chronological()
	if len(ps) < 2 {
		return Price{}, false
	}
	return ps[len(ps)-2], true
}

// ChangeSincePrevious is Latest minus Previous in cents (positive = price
// went up); ok is false with fewer than two observations.
func (o Option) ChangeSincePrevious() (int64, bool) {
	l, ok := o.Latest()
	if !ok {
		return 0, false
	}
	p, ok := o.Previous()
	if !ok {
		return 0, false
	}
	return l.TotalCents - p.TotalCents, true
}

// Lowest is the cheapest observation (earliest on ties).
func (o Option) Lowest() (Price, bool) {
	var best Price
	found := false
	for _, p := range o.chronological() {
		if !found || p.TotalCents < best.TotalCents {
			best, found = p, true
		}
	}
	return best, found
}

// Highest is the most expensive observation (earliest on ties).
func (o Option) Highest() (Price, bool) {
	var best Price
	found := false
	for _, p := range o.chronological() {
		if !found || p.TotalCents > best.TotalCents {
			best, found = p, true
		}
	}
	return best, found
}

// PerPerson divides a party total by party size, rounding half up. A party
// size below 1 is treated as 1.
func PerPerson(totalCents int64, party int) int64 {
	if party < 1 {
		party = 1
	}
	n := int64(party)
	if totalCents >= 0 {
		return (totalCents + n/2) / n
	}
	return -((-totalCents + n/2) / n)
}

// SortKey selects how Sort orders options.
type SortKey string

const (
	SortPrice     SortKey = "price"     // latest price ascending; unpriced last
	SortDeparture SortKey = "departure" // first outbound departure ascending
	SortDuration  SortKey = "duration"  // total travel time ascending
)

// SortKeys returns every key in display order.
func SortKeys() []SortKey { return []SortKey{SortPrice, SortDeparture, SortDuration} }

// Sort orders options in place by key (stable; ties keep input order).
// Options lacking the sorted-on value (no price, no legs) go last. An
// unknown key sorts by price.
func Sort(opts []Option, key SortKey) {
	type k struct {
		v  int64
		ok bool
	}
	keyOf := func(o Option) k {
		switch key {
		case SortDeparture:
			if d := o.Departure(); !d.IsZero() {
				return k{d.Unix(), true}
			}
		case SortDuration:
			if d, ok := o.TotalDuration(); ok {
				return k{int64(d), true}
			}
		default:
			if p, ok := o.Latest(); ok {
				return k{p.TotalCents, true}
			}
		}
		return k{}
	}
	sort.SliceStable(opts, func(i, j int) bool {
		a, b := keyOf(opts[i]), keyOf(opts[j])
		if a.ok != b.ok {
			return a.ok
		}
		return a.ok && a.v < b.v
	})
}
