package web

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lineleader/lineleader/internal/flight"
	"github.com/lineleader/lineleader/internal/ledger"
)

func TestSparkline(t *testing.T) {
	if s := newSparkline(nil); s.N != 0 || s.Points != "" {
		t.Errorf("empty: %+v", s)
	}
	one := newSparkline([]int64{50000})
	if one.N != 1 || one.Points == "" || one.LastX <= 0 {
		t.Errorf("single: %+v", one)
	}
	flat := newSparkline([]int64{100, 100, 100})
	if flat.N != 3 || len(strings.Fields(flat.Points)) != 3 {
		t.Errorf("flat: %+v", flat)
	}
	// Higher price = smaller y (nearer the top).
	s := newSparkline([]int64{100, 300, 200})
	pts := strings.Fields(s.Points)
	if len(pts) != 3 {
		t.Fatalf("points %q", s.Points)
	}
	var y [3]float64
	for i, p := range pts {
		var x float64
		if _, err := fmt.Sscanf(p, "%f,%f", &x, &y[i]); err != nil {
			t.Fatal(err)
		}
	}
	if !(y[1] < y[2] && y[2] < y[0]) {
		t.Errorf("y order wrong: %v", y)
	}
	for _, v := range y {
		if v < 0 || v > sparkH {
			t.Errorf("y %v outside viewBox", v)
		}
	}
}

func TestTimeAgo(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		t    time.Time
		want string
	}{
		{now.Add(-20 * time.Second), "just now"},
		{now.Add(-5 * time.Minute), "5m ago"},
		{now.Add(-3 * time.Hour), "3h ago"},
		{now.Add(-50 * time.Hour), "2d ago"},
		{now.Add(-40 * 24 * time.Hour), "Oct 30"},
	}
	for _, c := range cases {
		if got := timeAgo(now, c.t); got != c.want {
			t.Errorf("timeAgo(%v) = %q, want %q", now.Sub(c.t), got, c.want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	if got := formatDuration(5*time.Hour + 25*time.Minute); got != "5h 25m" {
		t.Error(got)
	}
	if got := formatDuration(2 * time.Hour); got != "2h" {
		t.Error(got)
	}
	if got := formatDuration(40 * time.Minute); got != "40m" {
		t.Error(got)
	}
}

func lt(s string) time.Time {
	v, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return v
}

func TestDirectionSummary(t *testing.T) {
	o := flight.Option{Legs: []flight.Leg{
		{Direction: flight.DirOut, Origin: "MCI", Destination: "ATL", Depart: lt("2027-01-05 08:15"), Arrive: lt("2027-01-05 10:40")},
		{Direction: flight.DirOut, Origin: "ATL", Destination: "MCO", Depart: lt("2027-01-05 11:30"), Arrive: lt("2027-01-05 13:05")},
		{Direction: flight.DirReturn, Origin: "MCO", Destination: "MCI", Depart: lt("2027-01-12 22:00"), Arrive: lt("2027-01-13 00:30")},
	}}
	out, ok := directionSummary(o, flight.DirOut, ledger.Trip{})
	if !ok {
		t.Fatal("no outbound")
	}
	if out.Date != "Tue Jan 5" || out.Times != "8:15am → 1:05pm" || out.Route != "MCI → MCO" || out.Stops != "1 stop" || out.Duration != "4h 50m" {
		t.Errorf("out: %+v", out)
	}
	ret, _ := directionSummary(o, flight.DirReturn, ledger.Trip{})
	if ret.Stops != "nonstop" || !strings.Contains(ret.Times, "+1") {
		t.Errorf("ret: %+v", ret)
	}
	if _, ok := directionSummary(flight.Option{}, flight.DirOut, ledger.Trip{}); ok {
		t.Error("empty option should have no summary")
	}
}

func TestChangeView(t *testing.T) {
	if c := changeView(-2000, true); c.Class != "down" || c.Label != "▼ $20.00" {
		t.Errorf("%+v", c)
	}
	if c := changeView(12345, true); c.Class != "up" || c.Label != "▲ $123.45" {
		t.Errorf("%+v", c)
	}
	if c := changeView(0, true); c.Class != "flat" || c.Label != "no change" {
		t.Errorf("%+v", c)
	}
	if c := changeView(0, false); c.Label != "" {
		t.Errorf("%+v", c)
	}
}

func TestDirectionSummary_DateMismatch(t *testing.T) {
	o := flight.Option{Legs: []flight.Leg{
		{Direction: flight.DirOut, Origin: "MCI", Destination: "MCO", Depart: lt("2027-01-05 08:15"), Arrive: lt("2027-01-05 10:40")},
		{Direction: flight.DirReturn, Origin: "MCO", Destination: "MCI", Depart: lt("2027-01-12 22:00"), Arrive: lt("2027-01-13 00:30")},
	}}
	day := func(s string) time.Time { return lt(s + " 00:00") }
	match := ledger.Trip{StartDate: day("2027-01-05"), EndDate: day("2027-01-12")}
	if out, _ := directionSummary(o, flight.DirOut, match); out.DateMismatch {
		t.Errorf("matching outbound flagged: %+v", out)
	}
	if ret, _ := directionSummary(o, flight.DirReturn, match); ret.DateMismatch {
		t.Errorf("matching return flagged: %+v", ret)
	}
	off := ledger.Trip{StartDate: day("2027-01-02"), EndDate: day("2027-01-10")}
	out, _ := directionSummary(o, flight.DirOut, off)
	if !out.DateMismatch || out.ExpectedDate != "Sat Jan 2" {
		t.Errorf("out: %+v", out)
	}
	ret, _ := directionSummary(o, flight.DirReturn, off)
	if !ret.DateMismatch || ret.ExpectedDate != "Sun Jan 10" {
		t.Errorf("ret: %+v", ret)
	}
	// Unknown trip dates never mismatch.
	if out, _ := directionSummary(o, flight.DirOut, ledger.Trip{}); out.DateMismatch {
		t.Errorf("zero trip date flagged: %+v", out)
	}
}
