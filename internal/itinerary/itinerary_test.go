package itinerary

import (
	"strings"
	"testing"
	"time"
)

func d(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func tod(t *testing.T, s string) *TimeOfDay {
	t.Helper()
	v, err := ParseTimeOfDay(s)
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

func TestEnums(t *testing.T) {
	if got := len(Kinds()); got != 6 {
		t.Errorf("Kinds len = %d", got)
	}
	if KindDining.Label() != "Dining reservation" || !KindPark.Valid() || Kind("x").Valid() {
		t.Error("kind label/valid")
	}
	if !MealSlot("").Valid() || !MealLunch.Valid() || MealSlot("brunch").Valid() {
		t.Error("meal slot valid")
	}
	if MealDinner.Label() != "Dinner" {
		t.Error("meal label")
	}
	if MealSourceRoom.Label() != "Cook in room" || MealSource("").Valid() {
		t.Error("meal source")
	}
	if LLPassMulti.Label() != "Multi Pass" || !LLPass("").Valid() || LLPass("x").Valid() {
		t.Error("ll pass")
	}
	if ModeMinnieVan.Label() != "Minnie Van" || TransportMode("").Valid() || !ModeBus.Valid() {
		t.Error("mode")
	}
	if ModePlane.Label() != "Flight" || !ModePlane.Valid() {
		t.Error("plane mode")
	}
	for _, f := range []func() int{
		func() int { return len(MealSlots()) },
		func() int { return len(MealSources()) },
		func() int { return len(LLPasses()) },
		func() int { return len(TransportModes()) },
	} {
		if f() == 0 {
			t.Error("empty list")
		}
	}
}

func TestParks(t *testing.T) {
	ps := Parks()
	if len(ps) != 12 || ps[0].Code != "MK" || ps[0].Destination != "Walt Disney World" {
		t.Fatalf("parks = %+v", ps)
	}
	if p, ok := ParkByCode("DCA"); !ok || p.Name != "Disney California Adventure" || p.Destination != "Disneyland Resort" {
		t.Errorf("DCA = %+v %v", p, ok)
	}
	if _, ok := ParkByCode("nope"); ok {
		t.Error("unknown park found")
	}
	if p, _ := ParkByCode("OTHER"); p.Destination != "" {
		t.Error("OTHER destination")
	}
}

func TestTimeOfDay(t *testing.T) {
	cases := []struct {
		in      string
		want    TimeOfDay
		str, lb string
		bad     bool
	}{
		{"00:00", 0, "00:00", "12:00 AM", false},
		{"09:05", 545, "09:05", "9:05 AM", false},
		{"12:30", 750, "12:30", "12:30 PM", false},
		{"23:59", 1439, "23:59", "11:59 PM", false},
		{"13:00", 780, "13:00", "1:00 PM", false},
		{"24:00", 0, "", "", true},
		{"9", 0, "", "", true},
		{"ab:cd", 0, "", "", true},
		{"10:60", 0, "", "", true},
	}
	for _, c := range cases {
		got, err := ParseTimeOfDay(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("%q: want error", c.in)
			}
			continue
		}
		if err != nil || got != c.want || got.String() != c.str || got.Label() != c.lb {
			t.Errorf("%q: got %v %q %q err %v", c.in, got, got.String(), got.Label(), err)
		}
	}
}

func TestValidate(t *testing.T) {
	day := d(t, "2026-06-01")
	cases := []struct {
		name    string
		it      Item
		wantErr string // substring; "" = valid
	}{
		{"park ok", Item{Kind: KindPark, Day: day, Park: "MK"}, ""},
		{"park timed", Item{Kind: KindPark, Day: day, Park: "MK", Start: tod(t, "09:00"), End: tod(t, "14:00")}, ""},
		{"park unknown", Item{Kind: KindPark, Day: day, Park: "ZZ"}, "park"},
		{"park missing", Item{Kind: KindPark, Day: day}, "park"},
		{"bad kind", Item{Kind: "x", Day: day}, "kind"},
		{"no day", Item{Kind: KindNote, Title: "x"}, "day"},
		{"end without start", Item{Kind: KindNote, Day: day, Title: "x", End: tod(t, "10:00")}, "end"},
		{"start after end", Item{Kind: KindNote, Day: day, Title: "x", Start: tod(t, "11:00"), End: tod(t, "10:00")}, "before"},
		{"dining ok", Item{Kind: KindDining, Day: day, Title: "'Ohana", MealSlot: MealDinner, Park: "MK", Booked: true, Confirmation: "123", PartySize: 4}, ""},
		{"dining no title", Item{Kind: KindDining, Day: day}, "restaurant"},
		{"dining bad slot", Item{Kind: KindDining, Day: day, Title: "x", MealSlot: "brunch"}, "meal"},
		{"dining bad park", Item{Kind: KindDining, Day: day, Title: "x", Park: "ZZ"}, "park"},
		{"dining negative party", Item{Kind: KindDining, Day: day, Title: "x", PartySize: -1}, "party"},
		{"dining stray mode", Item{Kind: KindDining, Day: day, Title: "x", TransportMode: ModeBus}, "transport"},
		{"meal ok", Item{Kind: KindMeal, Day: day, MealSource: MealSourceRoom, MealSlot: MealBreakfast}, ""},
		{"meal no source", Item{Kind: KindMeal, Day: day, MealSlot: MealBreakfast}, "source"},
		{"meal no slot", Item{Kind: KindMeal, Day: day, MealSource: MealSourcePacked}, "meal"},
		{"meal stray park", Item{Kind: KindMeal, Day: day, MealSource: MealSourcePacked, MealSlot: MealLunch, Park: "MK"}, "park"},
		{"ll ok", Item{Kind: KindLightningLane, Day: day, Title: "Space Mountain", LLPass: LLPassSingle, Park: "MK"}, ""},
		{"ll no title", Item{Kind: KindLightningLane, Day: day}, "attraction"},
		{"ll bad pass", Item{Kind: KindLightningLane, Day: day, Title: "x", LLPass: "x"}, "pass"},
		{"transport ok", Item{Kind: KindTransport, Day: day, TransportMode: ModeBus, Origin: "Riviera", Destination: "EPCOT"}, ""},
		{"transport no mode", Item{Kind: KindTransport, Day: day, Origin: "a", Destination: "b"}, "mode"},
		{"transport no origin", Item{Kind: KindTransport, Day: day, TransportMode: ModeBus, Destination: "b"}, "origin"},
		{"transport no dest", Item{Kind: KindTransport, Day: day, TransportMode: ModeBus, Origin: "a"}, "destination"},
		{"note ok", Item{Kind: KindNote, Day: day, Title: "hi"}, ""},
		{"note no title", Item{Kind: KindNote, Day: day}, "note text"},
		{"note stray booked", Item{Kind: KindNote, Day: day, Title: "hi", Booked: true}, "booked"},
	}
	for _, c := range cases {
		err := c.it.Validate()
		if c.wantErr == "" {
			if err != nil {
				t.Errorf("%s: unexpected %v", c.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), c.wantErr) {
			t.Errorf("%s: err = %v, want containing %q", c.name, err, c.wantErr)
		}
	}
}

func TestNormalized(t *testing.T) {
	day := d(t, "2026-06-01")
	in := Item{Kind: KindNote, Day: day, Title: "  hi  ", Notes: " n ", Park: "MK", Booked: true,
		PartySize: 3, TransportMode: ModeBus, MealSlot: MealLunch, Origin: "x", LLPass: LLPassMulti}
	got := in.Normalized()
	want := Item{Kind: KindNote, Day: day, Title: "hi", Notes: "n"}
	if got != want {
		t.Errorf("got %+v want %+v", got, want)
	}
	if err := got.Validate(); err != nil {
		t.Error(err)
	}
	m := Item{Kind: KindMeal, Day: day, MealSource: MealSourceRoom, MealSlot: MealLunch, Title: " Pancakes ", Booked: true}.Normalized()
	if m.Booked || m.Title != "Pancakes" || m.MealSource != MealSourceRoom {
		t.Errorf("meal normalized %+v", m)
	}
}

func TestSummary(t *testing.T) {
	day := d(t, "2026-06-01")
	cases := []struct {
		it   Item
		want string
	}{
		{Item{Kind: KindPark, Day: day, Park: "MK"}, "Magic Kingdom"},
		{Item{Kind: KindDining, Day: day, Title: "'Ohana", MealSlot: MealDinner}, "Dinner · 'Ohana"},
		{Item{Kind: KindDining, Day: day, Title: "'Ohana"}, "'Ohana"},
		{Item{Kind: KindMeal, Day: day, MealSlot: MealBreakfast, MealSource: MealSourceRoom, Title: "Pancakes"}, "Breakfast · Cook in room · Pancakes"},
		{Item{Kind: KindMeal, Day: day, MealSlot: MealLunch, MealSource: MealSourcePacked}, "Lunch · Packed"},
		{Item{Kind: KindLightningLane, Day: day, Title: "Space Mountain"}, "Lightning Lane · Space Mountain"},
		{Item{Kind: KindTransport, Day: day, TransportMode: ModeBus, Origin: "Riviera", Destination: "EPCOT"}, "Bus · Riviera → EPCOT"},
		{Item{Kind: KindNote, Day: day, Title: "Pack ponchos"}, "Pack ponchos"},
	}
	for _, c := range cases {
		if got := c.it.Summary(); got != c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
}

func TestSortItems(t *testing.T) {
	d1, d2 := d(t, "2026-06-01"), d(t, "2026-06-02")
	items := []Item{
		{ID: 1, Day: d2, Kind: KindNote, Title: "later day"},
		{ID: 2, Day: d1, Kind: KindDining, MealSlot: MealDinner, Title: "dinner"},
		{ID: 3, Day: d1, Kind: KindNote, Title: "untimed"},
		{ID: 4, Day: d1, Kind: KindLightningLane, Start: tod(t, "10:00"), Title: "ll"},
		{ID: 5, Day: d1, Kind: KindPark, Park: "MK"},
		{ID: 6, Day: d1, Kind: KindMeal, MealSlot: MealBreakfast, MealSource: MealSourceRoom},
		{ID: 7, Day: d1, Kind: KindNote, Start: tod(t, "10:00"), Title: "tie"},
		{ID: 8, Day: d1, Kind: KindPark, Park: "EP", Start: tod(t, "07:00")},
	}
	SortItems(items)
	var ids []int64
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	want := []int64{5, 8, 6, 4, 7, 2, 3, 1}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("order = %v want %v", ids, want)
		}
	}
}

func TestDayRangeAndBuildDays(t *testing.T) {
	stays := []StaySpan{
		{Resort: "Riviera", CheckIn: d(t, "2026-06-02"), CheckOut: d(t, "2026-06-04")},
		{Resort: "Poly", CheckIn: d(t, "2026-06-04"), CheckOut: d(t, "2026-06-06")},
	}
	s, e := DayRange(d(t, "2026-06-01"), d(t, "2026-06-10"), stays, nil)
	if !s.Equal(d(t, "2026-06-02")) || !e.Equal(d(t, "2026-06-06")) {
		t.Errorf("stay range %v %v", s, e)
	}
	s, e = DayRange(d(t, "2026-06-01"), d(t, "2026-06-03"), nil, []Item{{Day: d(t, "2026-06-05")}, {Day: d(t, "2026-05-30")}})
	if !s.Equal(d(t, "2026-05-30")) || !e.Equal(d(t, "2026-06-05")) {
		t.Errorf("window range %v %v", s, e)
	}

	items := []Item{
		{ID: 2, Day: d(t, "2026-06-03"), Kind: KindNote, Title: "b"},
		{ID: 1, Day: d(t, "2026-06-03"), Kind: KindPark, Park: "MK"},
	}
	days := BuildDays(s, e, nil, nil)
	if len(days) != 7 || days[0].Resort != "" {
		t.Errorf("no stay days = %d", len(days))
	}
	s, e = DayRange(d(t, "2026-06-01"), d(t, "2026-06-10"), stays, items)
	days = BuildDays(s, e, stays, items)
	if len(days) != 5 {
		t.Fatalf("days = %d", len(days))
	}
	wantResort := []string{"Riviera", "Riviera", "Poly", "Poly", "Poly"}
	for i, w := range wantResort {
		if days[i].Resort != w {
			t.Errorf("day %d resort %q want %q", i, days[i].Resort, w)
		}
	}
	if len(days[1].Items) != 2 || days[1].Items[0].ID != 1 {
		t.Errorf("day 1 items = %+v", days[1].Items)
	}
	// checkout day with no following stay
	if days[4].Resort != "Poly" {
		t.Error("checkout day resort")
	}
}

func TestLightningLaneOpens(t *testing.T) {
	if _, ok := LightningLaneOpens(nil); ok {
		t.Error("want false")
	}
	got, ok := LightningLaneOpens([]StaySpan{
		{CheckIn: d(t, "2026-06-10"), CheckOut: d(t, "2026-06-12")},
		{CheckIn: d(t, "2026-06-08"), CheckOut: d(t, "2026-06-10")},
	})
	if !ok || !got.Equal(d(t, "2026-06-01")) {
		t.Errorf("got %v %v", got, ok)
	}
}

// ---------- Segments ----------

func segTitles(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}

func parkItem(t *testing.T, code, start, end string) Item {
	it := Item{Kind: KindPark, Park: code, Title: code}
	if start != "" {
		it.Start = tod(t, start)
	}
	if end != "" {
		it.End = tod(t, end)
	}
	return it
}

func eqStrs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSegments_SinglePark(t *testing.T) {
	items := []Item{
		parkItem(t, "AK", "", ""),
		{Kind: KindNote, Title: "n1"},
		{Kind: KindDining, Title: "d1", MealSlot: MealDinner},
	}
	segs, left := Segments(items)
	if len(segs) != 1 || len(left) != 0 {
		t.Fatalf("segs=%d left=%d", len(segs), len(left))
	}
	if segs[0].Park.Park != "AK" || !eqStrs(segTitles(segs[0].Items), []string{"n1", "d1"}) {
		t.Errorf("got %v", segTitles(segs[0].Items))
	}
}

func twoParks(t *testing.T) []Item {
	return []Item{parkItem(t, "AK", "07:30", "12:00"), parkItem(t, "RESORT", "13:30", "20:00")}
}

func TestSegments_ParkMatchedDining(t *testing.T) {
	items := append(twoParks(t), Item{Kind: KindDining, Title: "lunch", MealSlot: MealLunch, Park: "AK"},
		Item{Kind: KindDining, Title: "late", Park: "AK", Start: tod(t, "19:00")})
	segs, left := Segments(items)
	if len(left) != 0 || !eqStrs(segTitles(segs[0].Items), []string{"lunch", "late"}) || len(segs[1].Items) != 0 {
		t.Errorf("seg0=%v seg1=%v left=%v", segTitles(segs[0].Items), segTitles(segs[1].Items), segTitles(left))
	}
}

func TestSegments_TimeInGapGoesToEarlierSegment(t *testing.T) {
	items := append(twoParks(t), Item{Kind: KindTransport, Title: "bus", Start: tod(t, "12:30")})
	segs, _ := Segments(items)
	if !eqStrs(segTitles(segs[0].Items), []string{"bus"}) || len(segs[1].Items) != 0 {
		t.Errorf("seg0=%v seg1=%v", segTitles(segs[0].Items), segTitles(segs[1].Items))
	}
}

func TestSegments_TimeBeforeFirstGoesToFirst(t *testing.T) {
	items := append(twoParks(t), Item{Kind: KindTransport, Title: "early", Start: tod(t, "06:00")})
	segs, _ := Segments(items)
	if !eqStrs(segTitles(segs[0].Items), []string{"early"}) {
		t.Errorf("seg0=%v", segTitles(segs[0].Items))
	}
}

func TestSegments_UntimedDinnerHintGoesToSecond(t *testing.T) {
	items := append(twoParks(t),
		Item{Kind: KindMeal, Title: "dinner", MealSlot: MealDinner},
		Item{Kind: KindMeal, Title: "snack", MealSlot: MealSnack})
	segs, left := Segments(items)
	if !eqStrs(segTitles(segs[1].Items), []string{"dinner"}) {
		t.Errorf("seg1=%v", segTitles(segs[1].Items))
	}
	// A snack has no hint, so with two segments it is left over.
	if !eqStrs(segTitles(left), []string{"snack"}) {
		t.Errorf("left=%v", segTitles(left))
	}
}

func TestSegments_UntimedNoteIsLeftoverWithTwoSegments(t *testing.T) {
	items := append(twoParks(t), Item{Kind: KindNote, Title: "remember sunscreen"})
	segs, left := Segments(items)
	if len(segs[0].Items)+len(segs[1].Items) != 0 || !eqStrs(segTitles(left), []string{"remember sunscreen"}) {
		t.Errorf("left=%v", segTitles(left))
	}
}

func TestSegments_SameParkTwice(t *testing.T) {
	items := []Item{parkItem(t, "MK", "08:00", "12:00"), parkItem(t, "MK", "17:00", "22:00"),
		{Kind: KindDining, Title: "timed", Park: "MK", Start: tod(t, "18:00")},
		{Kind: KindDining, Title: "early", Park: "MK", Start: tod(t, "09:00")},
		{Kind: KindDining, Title: "untimed", Park: "MK"},
	}
	segs, left := Segments(items)
	if len(left) != 0 {
		t.Fatalf("left=%v", segTitles(left))
	}
	if !eqStrs(segTitles(segs[0].Items), []string{"early", "untimed"}) || !eqStrs(segTitles(segs[1].Items), []string{"timed"}) {
		t.Errorf("seg0=%v seg1=%v", segTitles(segs[0].Items), segTitles(segs[1].Items))
	}
}

func TestSegments_UntimedParkInheritsPreviousEnd(t *testing.T) {
	// The second park has no start, so it starts when the first ends (12:00).
	items := []Item{parkItem(t, "AK", "07:00", "12:00"), parkItem(t, "EP", "", ""),
		{Kind: KindTransport, Title: "t", Start: tod(t, "12:30")}}
	segs, _ := Segments(items)
	if !eqStrs(segTitles(segs[1].Items), []string{"t"}) {
		t.Errorf("seg1=%v", segTitles(segs[1].Items))
	}
}

func TestSegments_NoParks(t *testing.T) {
	items := []Item{{Kind: KindNote, Title: "a"}, {Kind: KindNote, Title: "b"}}
	segs, left := Segments(items)
	if len(segs) != 0 || !eqStrs(segTitles(left), []string{"a", "b"}) {
		t.Errorf("segs=%d left=%v", len(segs), segTitles(left))
	}
}
