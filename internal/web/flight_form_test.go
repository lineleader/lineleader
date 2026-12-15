package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/lineleader/lineleader/internal/flight"
)

func flightFormReq(v url.Values) *http.Request {
	r := httptest.NewRequest("POST", "/", strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func baseFlightValues() url.Values {
	return url.Values{
		"airline": {" Delta "}, "fare_class": {"main"}, "party_size": {"3"}, "label": {"Morning"},
		"booking_url": {"https://x.test"}, "notes": {"n"}, "price": {"1,234.50"},
		"leg_dir":    {"out", "out", "return", "return"},
		"leg_flight": {"dl1", "dl2", "dl3", ""},
		"leg_origin": {"mci", "atl", "mco", ""}, "leg_dest": {"atl", "mco", "mci", ""},
		"leg_depart_date": {"2027-01-05", "2027-01-05", "2027-01-12", ""},
		"leg_depart_time": {"08:00", "11:00", "18:00", ""},
		"leg_arrive_date": {"2027-01-05", "2027-01-05", "2027-01-12", ""},
		"leg_arrive_time": {"10:00", "12:30", "21:00", ""},
	}
}

func TestParseFlightForm_OK(t *testing.T) {
	f := parseFlightForm(flightFormReq(baseFlightValues()))
	o, price, hasPrice, err := f.option()
	o = o.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	if o.Airline != "Delta" || o.PartySize != 3 || o.FareClass != flight.FareMain || o.Label != "Morning" {
		t.Errorf("%+v", o)
	}
	if len(o.Legs) != 3 {
		t.Fatalf("blank leg should be skipped, got %d legs", len(o.Legs))
	}
	if o.Legs[0].Origin != "MCI" || o.Legs[2].Direction != flight.DirReturn || o.Legs[1].Depart.Hour() != 11 {
		t.Errorf("%+v", o.Legs)
	}
	if !hasPrice || price != 123450 {
		t.Errorf("price %v %v", price, hasPrice)
	}
}

func TestParseFlightForm_Errors(t *testing.T) {
	cases := map[string]func(v url.Values){
		"party":        func(v url.Values) { v.Set("party_size", "x") },
		"price":        func(v url.Values) { v.Set("price", "abc") },
		"depart":       func(v url.Values) { v["leg_depart_time"][0] = "soon" },
		"missing time": func(v url.Values) { v["leg_arrive_time"][0] = "" },
	}
	for name, mut := range cases {
		v := baseFlightValues()
		mut(v)
		f := parseFlightForm(flightFormReq(v))
		if _, _, _, err := f.option(); err == nil {
			t.Errorf("%s: want error", name)
		}
		// Raw values survive for re-rendering.
		if f.Airline != " Delta " || len(f.Legs) != 4 {
			t.Errorf("%s: raw values lost: %+v", name, f)
		}
	}
}

func TestParseFlightForm_NoPrice(t *testing.T) {
	v := baseFlightValues()
	v.Set("price", "")
	_, _, has, err := parseFlightForm(flightFormReq(v)).option()
	if err != nil || has {
		t.Errorf("err=%v has=%v", err, has)
	}
}

func TestLegForm_BlankIgnoresPrefilledDates(t *testing.T) {
	if !(legForm{DepartDate: "2027-01-12", ArriveDate: "2027-01-12"}).blank() {
		t.Error("date-only leg should be blank")
	}
	if (legForm{DepartDate: "2027-01-12", DepartTime: "08:00"}).blank() {
		t.Error("leg with a time is not blank")
	}
	v := baseFlightValues()
	v["leg_depart_date"][3], v["leg_arrive_date"][3] = "2027-01-12", "2027-01-12"
	o, _, _, err := parseFlightForm(flightFormReq(v)).option()
	if err != nil || len(o.Legs) != 3 {
		t.Errorf("prefilled untouched leg should be skipped: %v %d", err, len(o.Legs))
	}
}

func TestFormFromOption_SplitsDateAndTime(t *testing.T) {
	o := flight.Option{Legs: []flight.Leg{{Direction: flight.DirOut, Depart: lt("2027-01-05 08:15"), Arrive: lt("2027-01-05 13:05")}}}
	l := formFromOption(o).Legs[0]
	if l.DepartDate != "2027-01-05" || l.DepartTime != "08:15" || l.ArriveDate != "2027-01-05" || l.ArriveTime != "13:05" {
		t.Errorf("%+v", l)
	}
}
