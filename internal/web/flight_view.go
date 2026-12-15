package web

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/lineleader/lineleader/internal/flight"
	"github.com/lineleader/lineleader/internal/ledger"
)

// Sparkline viewBox. The SVG is scaled by CSS; these are only coordinates.
const (
	sparkW   = 100.0
	sparkH   = 28.0
	sparkPad = 3.0
)

// sparkline is a server-rendered price history: a polyline in a fixed
// viewBox plus the position of the latest point (drawn as a dot, which is
// also the only thing visible for a single observation).
type sparkline struct {
	N            int
	Points       string // "x,y x,y ..." for <polyline points>
	LastX, LastY float64
}

// newSparkline plots vals (oldest first) left to right, higher prices
// nearer the top. Zero values give an empty sparkline (N == 0); one value a
// lone centered dot; a flat series a horizontal line mid-height.
func newSparkline(vals []int64) sparkline {
	s := sparkline{N: len(vals)}
	if len(vals) == 0 {
		return s
	}
	lo, hi := vals[0], vals[0]
	for _, v := range vals {
		lo, hi = min(lo, v), max(hi, v)
	}
	pts := make([]string, len(vals))
	for i, v := range vals {
		x := sparkW / 2
		if len(vals) > 1 {
			x = sparkPad + float64(i)*(sparkW-2*sparkPad)/float64(len(vals)-1)
		}
		y := sparkH / 2
		if hi > lo {
			y = sparkPad + float64(hi-v)/float64(hi-lo)*(sparkH-2*sparkPad)
		}
		pts[i] = fmt.Sprintf("%.1f,%.1f", x, y)
		s.LastX, s.LastY = x, y
	}
	s.Points = strings.Join(pts, " ")
	return s
}

// timeAgo renders how long before now t was: "just now", "5m ago", "3h ago",
// "2d ago", and past a month the plain date ("Oct 30").
func timeAgo(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
	}
	return t.Format("Jan 2")
}

// formatDuration renders d as "5h 25m", "2h" or "40m".
func formatDuration(d time.Duration) string {
	h, m := int(d/time.Hour), int(d%time.Hour/time.Minute)
	switch {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}

// dirSummaryView is one direction of an option condensed for a table cell.
type dirSummaryView struct {
	Label    string // "Outbound" / "Return"
	Date     string // "Tue Jan 5"
	Times    string // "8:15am → 1:05pm" (+N when arriving on a later day)
	Route    string // "MCI → MCO"
	Stops    string // "nonstop" / "1 stop"
	Duration string
	Flights  string // "DL 123, DL 456"

	// DateMismatch is set when the first leg departs on a different day than
	// the trip's start (outbound) or end (return); ExpectedDate is that trip
	// date ("Sat Jan 2"). Never set when the trip date is unknown.
	DateMismatch bool
	ExpectedDate string
}

func directionSummary(o flight.Option, d flight.Direction, trip ledger.Trip) (dirSummaryView, bool) {
	var legs []flight.Leg
	for _, l := range o.Legs {
		if l.Direction == d {
			legs = append(legs, l)
		}
	}
	if len(legs) == 0 {
		return dirSummaryView{}, false
	}
	first, last := legs[0], legs[len(legs)-1]
	v := dirSummaryView{
		Label: d.Label(),
		Date:  first.Depart.Format("Mon Jan 2"),
		Times: first.Depart.Format("3:04pm") + " → " + last.Arrive.Format("3:04pm"),
		Route: first.Origin + " → " + last.Destination,
	}
	expected := trip.StartDate
	if d == flight.DirReturn {
		expected = trip.EndDate
	}
	if !expected.IsZero() {
		v.ExpectedDate = expected.Format("Mon Jan 2")
		v.DateMismatch = first.Depart.Format(legDateLayout) != expected.Format(legDateLayout)
	}
	dayOf := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	if n := int(dayOf(last.Arrive).Sub(dayOf(first.Depart)) / (24 * time.Hour)); n > 0 {
		v.Times += fmt.Sprintf(" +%d", n)
	}
	switch n := len(legs) - 1; n {
	case 0:
		v.Stops = "nonstop"
	case 1:
		v.Stops = "1 stop"
	default:
		v.Stops = fmt.Sprintf("%d stops", n)
	}
	if dur, ok := o.Duration(d); ok {
		v.Duration = formatDuration(dur)
	}
	var nums []string
	for _, l := range legs {
		if l.FlightNumber != "" {
			nums = append(nums, l.FlightNumber)
		}
	}
	v.Flights = strings.Join(nums, ", ")
	return v, true
}

// changeView is the price delta since the previous check, styled by Class:
// "down" (good), "up" (bad), "flat", or "" when there is nothing to compare.
type changeBadge struct {
	Class string
	Label string
}

func changeView(delta int64, ok bool) changeBadge {
	switch {
	case !ok:
		return changeBadge{}
	case delta < 0:
		return changeBadge{"down", "▼ " + ledger.FormatUSD(ledger.Cents(-delta))}
	case delta > 0:
		return changeBadge{"up", "▲ " + ledger.FormatUSD(ledger.Cents(delta))}
	}
	return changeBadge{"flat", "no change"}
}

// centsInput renders cents as a plain decimal for a number input ("123.40").
func centsInput(c int64) string { return fmt.Sprintf("%d.%02d", c/100, c%100) }

type priceRowView struct {
	ID       int64
	Total    string
	Observed string // "Dec 9, 2026 3:04pm"
}

// flightRowView is one option, render-ready.
type flightRowView struct {
	ID           int64
	Airline      string
	Fare         string
	Label        string
	Party        int
	Out, Ret     *dirSummaryView
	HasPrice     bool
	Total        string
	PerPerson    string
	Change       changeBadge
	Lowest       string
	LowestIsNow  bool
	Checked      string // "2h ago"
	CheckedTitle string // full timestamp
	Spark        sparkline
	Purchased    bool
	Dimmed       bool
	Paid         string
	Confirmation string
	BookingURL   string
	Notes        string
	Prices       []priceRowView // newest first
	LatestInput  string         // prefill for the paid / price fields
}

func buildFlightRow(o flight.Option, trip ledger.Trip, anyPurchased bool, now time.Time) flightRowView {
	v := flightRowView{
		ID: o.ID, Airline: o.Airline, Fare: o.FareClass.Label(), Label: o.Label, Party: o.PartySize,
		Purchased: o.Purchased(), Dimmed: anyPurchased && !o.Purchased(),
		Confirmation: o.Confirmation, BookingURL: o.BookingURL, Notes: o.Notes,
	}
	if s, ok := directionSummary(o, flight.DirOut, trip); ok {
		v.Out = &s
	}
	if s, ok := directionSummary(o, flight.DirReturn, trip); ok {
		v.Ret = &s
	}
	if o.PaidCents != nil {
		v.Paid = ledger.FormatUSD(ledger.Cents(*o.PaidCents))
	}
	ps := append([]flight.Price(nil), o.Prices...)
	sort.SliceStable(ps, func(i, j int) bool {
		if !ps[i].ObservedAt.Equal(ps[j].ObservedAt) {
			return ps[i].ObservedAt.Before(ps[j].ObservedAt)
		}
		return ps[i].ID < ps[j].ID
	})
	totals := make([]int64, len(ps))
	for i, p := range ps {
		totals[i] = p.TotalCents
	}
	v.Spark = newSparkline(totals)
	for i := len(ps) - 1; i >= 0; i-- {
		p := ps[i]
		v.Prices = append(v.Prices, priceRowView{
			ID: p.ID, Total: ledger.FormatUSD(ledger.Cents(p.TotalCents)),
			Observed: p.ObservedAt.Format("Jan 2, 2006 3:04pm"),
		})
	}
	if latest, ok := o.Latest(); ok {
		v.HasPrice = true
		v.Total = ledger.FormatUSD(ledger.Cents(latest.TotalCents))
		v.PerPerson = ledger.FormatUSD(ledger.Cents(flight.PerPerson(latest.TotalCents, o.PartySize)))
		v.Checked = timeAgo(now, latest.ObservedAt)
		v.CheckedTitle = latest.ObservedAt.Format("Jan 2, 2006 3:04pm")
		v.LatestInput = centsInput(latest.TotalCents)
		delta, ok := o.ChangeSincePrevious()
		v.Change = changeView(delta, ok)
		if low, ok := o.Lowest(); ok {
			v.Lowest = ledger.FormatUSD(ledger.Cents(low.TotalCents))
			v.LowestIsNow = low.TotalCents == latest.TotalCents && len(ps) > 1
		}
	}
	return v
}
