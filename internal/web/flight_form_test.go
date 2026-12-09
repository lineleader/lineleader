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
		"leg_depart": {"2027-01-05T08:00", "2027-01-05T11:00", "2027-01-12T18:00", ""},
		"leg_arrive": {"2027-01-05T10:00", "2027-01-05T12:30", "2027-01-12T21:00", ""},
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
		"party":  func(v url.Values) { v.Set("party_size", "x") },
		"price":  func(v url.Values) { v.Set("price", "abc") },
		"depart": func(v url.Values) { v["leg_depart"][0] = "tomorrow" },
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
