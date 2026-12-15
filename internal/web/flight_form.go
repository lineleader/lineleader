package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lineleader/lineleader/internal/flight"
	"github.com/lineleader/lineleader/internal/ledger"
)

// Layouts of the split <input type="date"> and <input type="time"> fields.
const (
	legDateLayout = "2006-01-02"
	legTimeLayout = "15:04"
)

// legForm holds one leg's raw field values so a rejected submit can be
// re-rendered exactly as typed.
type legForm struct {
	Dir, Flight, Origin, Dest                      string
	DepartDate, DepartTime, ArriveDate, ArriveTime string
}

// blank ignores the date fields: they may be prefilled from the trip's dates,
// so an untouched prefilled leg still counts as not entered.
func (l legForm) blank() bool {
	return strings.TrimSpace(l.Flight+l.Origin+l.Dest+l.DepartTime+l.ArriveTime) == ""
}

// flightForm is the raw option form. Leg fields are parallel arrays
// (leg_dir[i], leg_origin[i], ...) so legs can be added and removed
// client-side without renumbering.
type flightForm struct {
	Airline, Fare, Party, Label, URL, Notes, Price string
	Legs                                           []legForm
}

func parseFlightForm(r *http.Request) flightForm {
	_ = r.ParseForm()
	f := r.PostForm
	ff := flightForm{
		Airline: f.Get("airline"), Fare: f.Get("fare_class"), Party: f.Get("party_size"),
		Label: f.Get("label"), URL: f.Get("booking_url"), Notes: f.Get("notes"), Price: f.Get("price"),
	}
	at := func(key string, i int) string {
		if v := f[key]; i < len(v) {
			return v[i]
		}
		return ""
	}
	for i := range f["leg_dir"] {
		ff.Legs = append(ff.Legs, legForm{
			Dir: at("leg_dir", i), Flight: at("leg_flight", i), Origin: at("leg_origin", i),
			Dest: at("leg_dest", i), DepartDate: at("leg_depart_date", i), DepartTime: at("leg_depart_time", i),
			ArriveDate: at("leg_arrive_date", i), ArriveTime: at("leg_arrive_time", i),
		})
	}
	return ff
}

// option converts the raw form into a flight.Option (ID/TripID unset; blank
// legs skipped) plus the optional initial price. Errors are user-facing;
// domain validation (airports, chronology) is left to the store.
func (ff flightForm) option() (o flight.Option, price ledger.Cents, hasPrice bool, err error) {
	o = flight.Option{
		Airline: ff.Airline, FareClass: flight.FareClass(ff.Fare), Label: ff.Label,
		BookingURL: ff.URL, Notes: ff.Notes,
	}
	n, perr := strconv.Atoi(strings.TrimSpace(ff.Party))
	if perr != nil {
		return o, 0, false, errors.New("Party size must be a whole number.")
	}
	o.PartySize = n
	if s := strings.TrimSpace(ff.Price); s != "" {
		c, perr := parseDollars(s)
		if perr != nil {
			return o, 0, false, perr
		}
		price, hasPrice = c, true
	}
	n = 0 // counts non-blank legs, matching how the store numbers them
	for _, l := range ff.Legs {
		if l.blank() {
			continue
		}
		n++
		dep, derr := parseLegTime(l.DepartDate, l.DepartTime)
		arr, aerr := parseLegTime(l.ArriveDate, l.ArriveTime)
		if derr != nil || aerr != nil {
			return o, 0, false, fmt.Errorf("Leg %d: enter departure and arrival date and time.", n)
		}
		o.Legs = append(o.Legs, flight.Leg{
			Direction: flight.Direction(l.Dir), FlightNumber: l.Flight, Origin: l.Origin,
			Destination: l.Dest, Depart: dep, Arrive: arr,
		})
	}
	return o, price, hasPrice, nil
}

// parseLegTime combines a date field and a time field.
func parseLegTime(date, clock string) (time.Time, error) {
	return time.Parse(legDateLayout+" "+legTimeLayout, strings.TrimSpace(date)+" "+strings.TrimSpace(clock))
}

// parseDollars parses a user-typed dollar amount ("412.50", "$1,234").
func parseDollars(s string) (ledger.Cents, error) {
	s = strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(s), "$"), ",", "")
	c, err := ledger.ParseCents(s)
	if err != nil || c < 0 {
		return 0, errors.New("The price must be a dollar amount like 412.50.")
	}
	return c, nil
}

// formFromOption seeds the form for editing.
func formFromOption(o flight.Option) flightForm {
	ff := flightForm{
		Airline: o.Airline, Fare: string(o.FareClass), Party: strconv.Itoa(o.PartySize),
		Label: o.Label, URL: o.BookingURL, Notes: o.Notes,
	}
	for _, l := range o.Legs {
		ff.Legs = append(ff.Legs, legForm{
			Dir: string(l.Direction), Flight: l.FlightNumber, Origin: l.Origin, Dest: l.Destination,
			DepartDate: l.Depart.Format(legDateLayout), DepartTime: l.Depart.Format(legTimeLayout),
			ArriveDate: l.Arrive.Format(legDateLayout), ArriveTime: l.Arrive.Format(legTimeLayout),
		})
	}
	return ff
}
