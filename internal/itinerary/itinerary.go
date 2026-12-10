// Package itinerary models a trip's day-by-day plan: parks, dining
// reservations, self-catered meals, Lightning Lane selections, transport and
// free-form notes. It is pure domain logic with no database or web
// dependencies; internal/ledger persists Items and internal/web renders them.
package itinerary

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Kind discriminates what an Item is.
type Kind string

const (
	KindPark          Kind = "park"
	KindDining        Kind = "dining" // table-service reservation (ADR)
	KindMeal          Kind = "meal"   // self-catered meal
	KindLightningLane Kind = "lightning_lane"
	KindTransport     Kind = "transport"
	KindNote          Kind = "note"
)

// Kinds returns every kind in display order.
func Kinds() []Kind {
	return []Kind{KindPark, KindDining, KindMeal, KindLightningLane, KindTransport, KindNote}
}

// Label is the human-readable name of k.
func (k Kind) Label() string {
	switch k {
	case KindPark:
		return "Park"
	case KindDining:
		return "Dining reservation"
	case KindMeal:
		return "Meal"
	case KindLightningLane:
		return "Lightning Lane"
	case KindTransport:
		return "Transport"
	case KindNote:
		return "Note"
	}
	return string(k)
}

// Valid reports whether k is a known kind.
func (k Kind) Valid() bool {
	for _, v := range Kinds() {
		if k == v {
			return true
		}
	}
	return false
}

// MealSlot is the part of the day a meal belongs to. "" means unspecified.
type MealSlot string

const (
	MealBreakfast MealSlot = "breakfast"
	MealLunch     MealSlot = "lunch"
	MealDinner    MealSlot = "dinner"
	MealSnack     MealSlot = "snack"
)

// MealSlots returns the non-empty slots in display order.
func MealSlots() []MealSlot {
	return []MealSlot{MealBreakfast, MealLunch, MealDinner, MealSnack}
}

func (m MealSlot) Label() string {
	switch m {
	case MealBreakfast:
		return "Breakfast"
	case MealLunch:
		return "Lunch"
	case MealDinner:
		return "Dinner"
	case MealSnack:
		return "Snack"
	}
	return string(m)
}

// Valid reports whether m is "" or a known slot.
func (m MealSlot) Valid() bool {
	if m == "" {
		return true
	}
	for _, v := range MealSlots() {
		if m == v {
			return true
		}
	}
	return false
}

// defaultTime is the sort time used for an untimed item in this slot.
func (m MealSlot) defaultTime() (TimeOfDay, bool) {
	switch m {
	case MealBreakfast:
		return 8 * 60, true
	case MealLunch:
		return 12 * 60, true
	case MealSnack:
		return 15 * 60, true
	case MealDinner:
		return 18 * 60, true
	}
	return 0, false
}

// MealSource says where a self-catered meal comes from.
type MealSource string

const (
	MealSourceRoom   MealSource = "room"
	MealSourcePacked MealSource = "packed"
)

func MealSources() []MealSource { return []MealSource{MealSourceRoom, MealSourcePacked} }

func (m MealSource) Label() string {
	switch m {
	case MealSourceRoom:
		return "Cook in room"
	case MealSourcePacked:
		return "Packed"
	}
	return string(m)
}

// Valid reports whether m is a known source ("" is not valid).
func (m MealSource) Valid() bool {
	for _, v := range MealSources() {
		if m == v {
			return true
		}
	}
	return false
}

// LLPass is the Lightning Lane pass type. "" means unspecified.
type LLPass string

const (
	LLPassMulti  LLPass = "multi"
	LLPassSingle LLPass = "single"
)

// LLPasses returns the non-empty pass types.
func LLPasses() []LLPass { return []LLPass{LLPassMulti, LLPassSingle} }

func (p LLPass) Label() string {
	switch p {
	case LLPassMulti:
		return "Multi Pass"
	case LLPassSingle:
		return "Single Pass"
	}
	return string(p)
}

// Valid reports whether p is "" or a known pass.
func (p LLPass) Valid() bool { return p == "" || p == LLPassMulti || p == LLPassSingle }

// TransportMode is how the party gets from Origin to Destination.
type TransportMode string

const (
	ModeBus       TransportMode = "bus"
	ModeMonorail  TransportMode = "monorail"
	ModeSkyliner  TransportMode = "skyliner"
	ModeBoat      TransportMode = "boat"
	ModeWalk      TransportMode = "walk"
	ModeCar       TransportMode = "car"
	ModeRideshare TransportMode = "rideshare"
	ModeMinnieVan TransportMode = "minnie_van"
	ModePlane     TransportMode = "plane"
	ModeOther     TransportMode = "other"
)

func TransportModes() []TransportMode {
	return []TransportMode{ModeBus, ModeMonorail, ModeSkyliner, ModeBoat, ModeWalk, ModeCar, ModeRideshare, ModeMinnieVan, ModePlane, ModeOther}
}

func (m TransportMode) Label() string {
	switch m {
	case ModeBus:
		return "Bus"
	case ModeMonorail:
		return "Monorail"
	case ModeSkyliner:
		return "Skyliner"
	case ModeBoat:
		return "Boat"
	case ModeWalk:
		return "Walk"
	case ModeCar:
		return "Car"
	case ModeRideshare:
		return "Rideshare"
	case ModeMinnieVan:
		return "Minnie Van"
	case ModePlane:
		return "Flight"
	case ModeOther:
		return "Other"
	}
	return string(m)
}

// Valid reports whether m is a known mode ("" is not valid).
func (m TransportMode) Valid() bool {
	for _, v := range TransportModes() {
		if m == v {
			return true
		}
	}
	return false
}

// Park is one entry in the fixed park catalog.
type Park struct {
	Code        string
	Name        string
	Destination string
}

var parks = []Park{
	{"MK", "Magic Kingdom", "Walt Disney World"},
	{"EP", "EPCOT", "Walt Disney World"},
	{"HS", "Hollywood Studios", "Walt Disney World"},
	{"AK", "Animal Kingdom", "Walt Disney World"},
	{"TL", "Typhoon Lagoon", "Walt Disney World"},
	{"BB", "Blizzard Beach", "Walt Disney World"},
	{"DS", "Disney Springs", "Walt Disney World"},
	{"DL", "Disneyland Park", "Disneyland Resort"},
	{"DCA", "Disney California Adventure", "Disneyland Resort"},
	{"DTD", "Downtown Disney", "Disneyland Resort"},
	{"RESORT", "Resort day", ""},
	{"OTHER", "Other", ""},
}

// Parks returns the park catalog in display order (a copy).
func Parks() []Park { return append([]Park(nil), parks...) }

// ParkByCode looks up a park by its code.
func ParkByCode(code string) (Park, bool) {
	for _, p := range parks {
		if p.Code == code {
			return p, true
		}
	}
	return Park{}, false
}

// TimeOfDay is minutes since midnight.
type TimeOfDay int

// ParseTimeOfDay parses a 24-hour "HH:MM" string.
func ParseTimeOfDay(s string) (TimeOfDay, error) {
	var h, m int
	if len(s) != 5 || s[2] != ':' {
		return 0, fmt.Errorf("invalid time %q, want HH:MM", s)
	}
	if _, err := fmt.Sscanf(s, "%02d:%02d", &h, &m); err != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, fmt.Errorf("invalid time %q, want HH:MM", s)
	}
	return TimeOfDay(h*60 + m), nil
}

// String formats t as 24-hour "HH:MM".
func (t TimeOfDay) String() string { return fmt.Sprintf("%02d:%02d", int(t)/60, int(t)%60) }

// Label formats t like "9:05 AM".
func (t TimeOfDay) Label() string {
	h, m := int(t)/60, int(t)%60
	suffix := "AM"
	if h >= 12 {
		suffix = "PM"
	}
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	return fmt.Sprintf("%d:%02d %s", h12, m, suffix)
}

// Item is one planned thing on one day of a trip. Which fields apply depends
// on Kind; see Validate and Normalized.
type Item struct {
	ID, TripID    int64
	Day           time.Time // date, UTC midnight
	Kind          Kind
	Start, End    *TimeOfDay
	Title         string // restaurant / attraction / meal description / note text
	Park          string // park code
	MealSlot      MealSlot
	MealSource    MealSource
	LLPass        LLPass
	Booked        bool
	Confirmation  string
	PartySize     int // 0 = unset
	TransportMode TransportMode
	Origin        string
	Destination   string
	Notes         string
	UpdatedAt     time.Time
}

// applies lists which optional fields a kind uses. Start, End, Notes, Title
// are handled separately (Title applies to every kind).
type applies struct {
	park, mealSlot, mealSource, llPass, booked, confirmation, partySize, transport bool
}

func appliesTo(k Kind) applies {
	switch k {
	case KindPark:
		return applies{park: true}
	case KindDining:
		return applies{park: true, mealSlot: true, booked: true, confirmation: true, partySize: true}
	case KindMeal:
		return applies{mealSlot: true, mealSource: true}
	case KindLightningLane:
		return applies{park: true, llPass: true, booked: true, confirmation: true}
	case KindTransport:
		return applies{transport: true, booked: true, confirmation: true}
	}
	return applies{}
}

// Normalized trims strings and clears every field that does not apply to the
// item's kind, so Validate can be called on user-submitted input.
func (it Item) Normalized() Item {
	a := appliesTo(it.Kind)
	it.Title = strings.TrimSpace(it.Title)
	it.Notes = strings.TrimSpace(it.Notes)
	it.Park = strings.TrimSpace(it.Park)
	it.Confirmation = strings.TrimSpace(it.Confirmation)
	it.Origin = strings.TrimSpace(it.Origin)
	it.Destination = strings.TrimSpace(it.Destination)
	if !a.park {
		it.Park = ""
	}
	if !a.mealSlot {
		it.MealSlot = ""
	}
	if !a.mealSource {
		it.MealSource = ""
	}
	if !a.llPass {
		it.LLPass = ""
	}
	if !a.booked {
		it.Booked = false
	}
	if !a.confirmation {
		it.Confirmation = ""
	}
	if !a.partySize {
		it.PartySize = 0
	}
	if !a.transport {
		it.TransportMode, it.Origin, it.Destination = "", "", ""
	}
	return it
}

// Validate checks the per-kind rules, returning a user-facing error.
func (it Item) Validate() error {
	if !it.Kind.Valid() {
		return errors.New("Choose a valid kind of item.")
	}
	if it.Day.IsZero() {
		return errors.New("Choose a day.")
	}
	if it.End != nil && it.Start == nil {
		return errors.New("An end time needs a start time.")
	}
	if it.Start != nil && it.End != nil && *it.Start >= *it.End {
		return errors.New("The start time must be before the end time.")
	}
	if it.PartySize < 0 {
		return errors.New("Party size can't be negative.")
	}
	a := appliesTo(it.Kind)
	kind := strings.ToLower(it.Kind.Label())
	stray := func(set bool, name string) error {
		if set {
			return fmt.Errorf("%s does not apply to a %s item.", name, kind)
		}
		return nil
	}
	for _, e := range []error{
		stray(!a.park && it.Park != "", "Park"),
		stray(!a.mealSlot && it.MealSlot != "", "Meal slot"),
		stray(!a.mealSource && it.MealSource != "", "Meal source"),
		stray(!a.llPass && it.LLPass != "", "Lightning Lane pass"),
		stray(!a.booked && it.Booked, "Booked"),
		stray(!a.confirmation && it.Confirmation != "", "Confirmation"),
		stray(!a.partySize && it.PartySize != 0, "Party size"),
		stray(!a.transport && (it.TransportMode != "" || it.Origin != "" || it.Destination != ""), "Transport details"),
	} {
		if e != nil {
			return e
		}
	}
	if it.Park != "" {
		if _, ok := ParkByCode(it.Park); !ok {
			return fmt.Errorf("Unknown park %q.", it.Park)
		}
	}
	if !it.MealSlot.Valid() {
		return fmt.Errorf("Unknown meal slot %q.", string(it.MealSlot))
	}
	if !it.LLPass.Valid() {
		return fmt.Errorf("Unknown Lightning Lane pass %q.", string(it.LLPass))
	}
	switch it.Kind {
	case KindPark:
		if it.Park == "" {
			return errors.New("Choose a park.")
		}
	case KindDining:
		if it.Title == "" {
			return errors.New("Enter the restaurant.")
		}
	case KindMeal:
		if !it.MealSource.Valid() {
			return errors.New("Choose a meal source.")
		}
		if it.MealSlot == "" {
			return errors.New("Choose a meal slot (breakfast, lunch, dinner or snack).")
		}
	case KindLightningLane:
		if it.Title == "" {
			return errors.New("Enter the attraction.")
		}
	case KindTransport:
		if !it.TransportMode.Valid() {
			return errors.New("Choose a transport mode.")
		}
		if it.Origin == "" {
			return errors.New("Enter the origin.")
		}
		if it.Destination == "" {
			return errors.New("Enter the destination.")
		}
	case KindNote:
		if it.Title == "" {
			return errors.New("Enter the note text.")
		}
	}
	return nil
}

// Summary is a one-line human label for the item.
func (it Item) Summary() string {
	join := func(parts ...string) string {
		var out []string
		for _, p := range parts {
			if p != "" {
				out = append(out, p)
			}
		}
		return strings.Join(out, " · ")
	}
	switch it.Kind {
	case KindPark:
		if p, ok := ParkByCode(it.Park); ok {
			return p.Name
		}
		return it.Park
	case KindDining:
		return join(it.MealSlot.Label(), it.Title)
	case KindMeal:
		src := ""
		if it.MealSource != "" {
			src = it.MealSource.Label()
		}
		return join(it.MealSlot.Label(), src, it.Title)
	case KindLightningLane:
		return join("Lightning Lane", it.Title)
	case KindTransport:
		return join(it.TransportMode.Label(), it.Origin+" → "+it.Destination)
	}
	return it.Title
}

func (it Item) sortKey() (untimedPark bool, minutes int) {
	if it.Kind == KindPark && it.Start == nil {
		return true, 0
	}
	if it.Start != nil {
		return false, int(*it.Start)
	}
	if t, ok := it.MealSlot.defaultTime(); ok {
		return false, int(t)
	}
	return false, 24 * 60
}

// SortItems orders items by day, then untimed park items first, then
// effective time (start, else meal-slot default, else end of day), then ID.
func SortItems(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if !a.Day.Equal(b.Day) {
			return a.Day.Before(b.Day)
		}
		ap, am := a.sortKey()
		bp, bm := b.sortKey()
		if ap != bp {
			return ap
		}
		if am != bm {
			return am < bm
		}
		return a.ID < b.ID
	})
}

// StaySpan is one resort stay, as far as the itinerary cares.
type StaySpan struct {
	Resort            string
	CheckIn, CheckOut time.Time
}

// Day is one calendar day of the itinerary.
type Day struct {
	Date   time.Time
	Resort string
	Items  []Item
}

// DayRange returns the inclusive date range to display: the stays' span if
// there are stays, else the trip window, extended to cover every item's day.
func DayRange(windowStart, windowEnd time.Time, stays []StaySpan, items []Item) (start, end time.Time) {
	start, end = windowStart, windowEnd
	if len(stays) > 0 {
		start, end = stays[0].CheckIn, stays[0].CheckOut
		for _, s := range stays[1:] {
			if s.CheckIn.Before(start) {
				start = s.CheckIn
			}
			if s.CheckOut.After(end) {
				end = s.CheckOut
			}
		}
	}
	for _, it := range items {
		if it.Day.Before(start) {
			start = it.Day
		}
		if it.Day.After(end) {
			end = it.Day
		}
	}
	return start, end
}

// BuildDays returns one Day per date in [start, end], items sorted, with
// Resort set from the stay covering that night (or the stay ending that day).
func BuildDays(start, end time.Time, stays []StaySpan, items []Item) []Day {
	sorted := append([]Item(nil), items...)
	SortItems(sorted)
	var days []Day
	for date := start; !date.After(end); date = date.AddDate(0, 0, 1) {
		day := Day{Date: date}
		for _, s := range stays {
			if !date.Before(s.CheckIn) && date.Before(s.CheckOut) {
				day.Resort = s.Resort
				break
			}
		}
		if day.Resort == "" {
			for _, s := range stays {
				if date.Equal(s.CheckOut) {
					day.Resort = s.Resort
					break
				}
			}
		}
		for _, it := range sorted {
			if it.Day.Equal(date) {
				day.Items = append(day.Items, it)
			}
		}
		days = append(days, day)
	}
	return days
}

// LightningLaneOpens is the date the 7-day Lightning Lane booking window
// opens for the earliest stay; false when there are no stays.
func LightningLaneOpens(stays []StaySpan) (time.Time, bool) {
	if len(stays) == 0 {
		return time.Time{}, false
	}
	first := stays[0].CheckIn
	for _, s := range stays[1:] {
		if s.CheckIn.Before(first) {
			first = s.CheckIn
		}
	}
	return first.AddDate(0, 0, -7), true
}

// Segment is one park block of a day and the items that happen during it.
type Segment struct {
	Park  Item
	Items []Item
}

// timeHint is the time an untimed meal or dining item is assumed to happen,
// used only to place it in a park segment. Snacks have no hint.
func timeHint(it Item) (TimeOfDay, bool) {
	if it.Kind != KindMeal && it.Kind != KindDining {
		return 0, false
	}
	switch it.MealSlot {
	case MealBreakfast:
		return 8 * 60, true
	case MealLunch:
		return 12 * 60, true
	case MealDinner:
		return 18 * 60, true
	}
	return 0, false
}

func (it Item) effectiveTime() (TimeOfDay, bool) {
	if it.Start != nil {
		return *it.Start, true
	}
	return timeHint(it)
}

// Segments splits one day's already-sorted items into park segments. Each
// park item heads a segment, in the order given. Every other item joins the
// first rule that applies: the segment of the park it names (when exactly one
// segment has that park); else the last segment starting at or before its
// effective time (its Start, else a meal hint of 8:00/12:00/18:00), or the
// first segment when it is earlier than all of them; else the only segment
// when there is just one. Anything left over, and every item when the day has
// no parks, is returned as leftover, in order. A park visited twice matches
// several segments, so the time rule then chooses among just those, falling
// back to the first when there is no time.
func Segments(items []Item) (segments []Segment, leftover []Item) {
	for _, it := range items {
		if it.Kind == KindPark {
			segments = append(segments, Segment{Park: it})
		}
	}
	// Effective start of each segment: own start, else the previous end, else
	// the previous effective start (0:00 for the first).
	starts := make([]TimeOfDay, len(segments))
	for i, s := range segments {
		switch {
		case s.Park.Start != nil:
			starts[i] = *s.Park.Start
		case i > 0 && segments[i-1].Park.End != nil:
			starts[i] = *segments[i-1].Park.End
		case i > 0:
			starts[i] = starts[i-1]
		}
	}
	// byTime picks, among candidate segment indexes (ascending), the last one
	// starting at or before t, else the first candidate.
	byTime := func(cands []int, t TimeOfDay) int {
		pick := cands[0]
		for _, i := range cands {
			if starts[i] <= t {
				pick = i
			}
		}
		return pick
	}
	all := make([]int, len(segments))
	for i := range all {
		all[i] = i
	}
	for _, it := range items {
		if it.Kind == KindPark {
			continue
		}
		cands := all
		matched := false
		if it.Park != "" {
			var m []int
			for i, s := range segments {
				if s.Park.Park == it.Park {
					m = append(m, i)
				}
			}
			if len(m) > 0 {
				cands, matched = m, true
			}
		}
		idx := -1
		switch {
		case matched && len(cands) == 1:
			idx = cands[0]
		case len(cands) == 0:
		default:
			if t, ok := it.effectiveTime(); ok {
				idx = byTime(cands, t)
			} else if matched || len(segments) == 1 {
				idx = cands[0]
			}
		}
		if idx < 0 {
			leftover = append(leftover, it)
			continue
		}
		segments[idx].Items = append(segments[idx].Items, it)
	}
	return segments, leftover
}
