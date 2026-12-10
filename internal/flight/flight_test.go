package flight

import (
	"strings"
	"testing"
	"time"
)

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func goodOption(t *testing.T) Option {
	return Option{
		Airline: "Delta", PartySize: 4, FareClass: FareMain,
		Legs: []Leg{
			{Direction: DirOut, FlightNumber: "dl 1234", Origin: "atl", Destination: "mco", Depart: at(t, "2026-06-01 08:00"), Arrive: at(t, "2026-06-01 09:45")},
			{Direction: DirReturn, FlightNumber: "DL 99", Origin: "MCO", Destination: "ATL", Depart: at(t, "2026-06-08 18:00"), Arrive: at(t, "2026-06-08 19:40")},
		},
	}
}

func TestNormalizedAndValidateOK(t *testing.T) {
	o := goodOption(t)
	o.Airline = "  Delta "
	n := o.Normalized()
	if n.Airline != "Delta" || n.Legs[0].Origin != "ATL" || n.Legs[0].FlightNumber != "DL 1234" {
		t.Errorf("normalized = %+v", n)
	}
	if n.Legs[0].Seq != 1 || n.Legs[1].Seq != 1 {
		t.Errorf("seq = %d %d", n.Legs[0].Seq, n.Legs[1].Seq)
	}
	if err := n.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

func TestValidateErrors(t *testing.T) {
	cases := map[string]struct {
		mut  func(*Option)
		want string
	}{
		"airline":   {func(o *Option) { o.Airline = " " }, "airline"},
		"no legs":   {func(o *Option) { o.Legs = nil }, "leg"},
		"party":     {func(o *Option) { o.PartySize = 0 }, "party"},
		"fare":      {func(o *Option) { o.FareClass = "cattle" }, "fare"},
		"airport":   {func(o *Option) { o.Legs[0].Origin = "ATLX" }, "airport"},
		"airport 2": {func(o *Option) { o.Legs[0].Destination = "" }, "airport"},
		"arrive":    {func(o *Option) { o.Legs[0].Arrive = o.Legs[0].Depart }, "arrive"},
		"direction": {func(o *Option) { o.Legs[0].Direction = "sideways" }, "direction"},
		"chrono": {func(o *Option) {
			o.Legs[1].Depart = at(t, "2026-05-01 08:00")
			o.Legs[1].Arrive = at(t, "2026-05-01 09:00")
			o.Legs[1].Direction = DirOut
		}, "order"},
		"neg paid":   {func(o *Option) { c := int64(-1); o.PaidCents = &c }, "paid"},
		"flight no.": {func(o *Option) { o.Legs[0].FlightNumber = strings.Repeat("x", 20) }, "flight"},
	}
	for name, c := range cases {
		o := goodOption(t)
		c.mut(&o)
		err := o.Normalized().Validate()
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), c.want) {
			t.Errorf("%s: err = %v, want contains %q", name, err, c.want)
		}
	}
}

func TestOvernightArrivalAndFareUnset(t *testing.T) {
	o := goodOption(t)
	o.FareClass = ""
	o.Legs[0].Depart = at(t, "2026-06-01 23:00")
	o.Legs[0].Arrive = at(t, "2026-06-02 06:00")
	if err := o.Normalized().Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

func TestConnectionsStopsDuration(t *testing.T) {
	o := goodOption(t)
	o.Legs = []Leg{
		{Direction: DirOut, Origin: "ATL", Destination: "CLT", Depart: at(t, "2026-06-01 08:00"), Arrive: at(t, "2026-06-01 09:00")},
		{Direction: DirOut, Origin: "CLT", Destination: "MCO", Depart: at(t, "2026-06-01 10:00"), Arrive: at(t, "2026-06-01 11:30")},
		{Direction: DirReturn, Origin: "MCO", Destination: "ATL", Depart: at(t, "2026-06-08 18:00"), Arrive: at(t, "2026-06-08 19:40")},
	}
	if err := o.Normalized().Validate(); err != nil {
		t.Fatal(err)
	}
	if o.Stops(DirOut) != 1 || o.Stops(DirReturn) != 0 {
		t.Errorf("stops %d %d", o.Stops(DirOut), o.Stops(DirReturn))
	}
	if d, ok := o.Duration(DirOut); !ok || d != 3*time.Hour+30*time.Minute {
		t.Errorf("duration = %v %v", d, ok)
	}
	if o.Stops("none") != 0 {
		t.Error("stops of absent direction")
	}
	one := Option{Legs: o.Legs[:2]}
	if _, ok := one.Duration(DirReturn); ok {
		t.Error("duration of absent direction should be !ok")
	}
	if d, _ := o.TotalDuration(); d != 3*time.Hour+30*time.Minute+100*time.Minute {
		t.Errorf("total = %v", d)
	}
	if got := o.Departure(); !got.Equal(at(t, "2026-06-01 08:00")) {
		t.Errorf("departure = %v", got)
	}
}

func prices(t *testing.T, v ...any) []Price {
	var out []Price
	for i := 0; i < len(v); i += 2 {
		out = append(out, Price{ID: int64(i/2 + 1), ObservedAt: at(t, v[i].(string)+" 00:00"), TotalCents: int64(v[i+1].(int))})
	}
	return out
}

func TestPriceMath(t *testing.T) {
	o := Option{PartySize: 3}
	if _, ok := o.Latest(); ok {
		t.Error("latest on empty")
	}
	if _, ok := o.ChangeSincePrevious(); ok {
		t.Error("change on empty")
	}
	// Deliberately unordered input.
	o.Prices = prices(t, "2026-01-03", 90000, "2026-01-01", 100000, "2026-01-02", 95000, "2026-01-04", 99999)
	if p, _ := o.Latest(); p.TotalCents != 99999 {
		t.Errorf("latest %d", p.TotalCents)
	}
	if p, _ := o.Previous(); p.TotalCents != 90000 {
		t.Errorf("previous %d", p.TotalCents)
	}
	if c, ok := o.ChangeSincePrevious(); !ok || c != 9999 {
		t.Errorf("change %d %v", c, ok)
	}
	if p, _ := o.First(); p.TotalCents != 100000 {
		t.Errorf("first %d", p.TotalCents)
	}
	if p, _ := o.Lowest(); p.TotalCents != 90000 {
		t.Errorf("lowest %d", p.TotalCents)
	}
	if p, _ := o.Highest(); p.TotalCents != 100000 {
		t.Errorf("highest %d", p.TotalCents)
	}
	if got := PerPerson(100, 3); got != 33 {
		t.Errorf("perperson %d", got)
	}
	if got := PerPerson(101, 2); got != 51 {
		t.Errorf("perperson round %d", got)
	}
	if got := PerPerson(100, 0); got != 100 {
		t.Errorf("perperson zero party %d", got)
	}
	single := Option{Prices: prices(t, "2026-01-01", 5)}
	if _, ok := single.Previous(); ok {
		t.Error("previous with one price")
	}
	if _, ok := single.ChangeSincePrevious(); ok {
		t.Error("change with one price")
	}
}

func TestSort(t *testing.T) {
	mk := func(id int64, dep string, hours int, pr ...any) Option {
		d := at(t, dep)
		return Option{ID: id, Legs: []Leg{{Direction: DirOut, Depart: d, Arrive: d.Add(time.Duration(hours) * time.Hour)}}, Prices: prices(t, pr...)}
	}
	opts := []Option{
		mk(1, "2026-06-01 12:00", 5),
		mk(2, "2026-06-01 09:00", 4, "2026-01-01", 500),
		mk(3, "2026-06-01 07:00", 8, "2026-01-01", 300),
	}
	ids := func() []int64 {
		var r []int64
		for _, o := range opts {
			r = append(r, o.ID)
		}
		return r
	}
	check := func(want ...int64) {
		t.Helper()
		got := ids()
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("got %v want %v", got, want)
			}
		}
	}
	Sort(opts, SortPrice)
	check(3, 2, 1)
	Sort(opts, SortDeparture)
	check(3, 2, 1)
	Sort(opts, SortDuration)
	check(2, 1, 3)
	Sort(opts, SortPrice)
	check(3, 2, 1)
}
