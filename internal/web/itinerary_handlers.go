package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lineleader/lineleader/internal/itinerary"
	"github.com/lineleader/lineleader/internal/ledger"
)

// defaultSSEHeartbeat keeps idle event streams alive through proxies, which
// commonly drop connections that are silent for 30-60s.
const defaultSSEHeartbeat = 25 * time.Second

// itineraryChangedEvent is the HX-Trigger event every itinerary mutation
// sends back to the submitting client. #itinerary-days listens for it (and
// for the identical event the SSE script raises for OTHER clients' edits),
// so there is exactly one refresh path: "itinerary-changed" on <body> makes
// the days grid re-fetch /trips/{id}/itinerary/days.
//
// Invariant: only #itinerary-days is ever swapped by a refresh. The item
// form lives in #panel, outside that region, so a live refresh triggered by
// someone else's edit can never wipe what the user is typing.
const itineraryChangedEvent = "itinerary-changed"

// ---------- view models ----------

type itineraryItemView struct {
	ID      int64
	Kind    string
	Badge   string
	Time    string
	Summary string
	// Short is Summary without the kind prefix the Badge already shows.
	Short    string
	Detail   string
	Notes    string
	Bookable bool
	Booked   bool
	// Rev changes whenever the item does (updated_at, which booked toggles
	// bump too). The TV view diffs it across live refreshes to flash what
	// changed.
	Rev int64
}

type itinerarySegmentView struct {
	Park  itineraryItemView
	Items []itineraryItemView
	// Label sits under the park block on a single-park day ("Full park day"
	// / "Partial day"); empty otherwise.
	Label string
	// HopLabel is "Park hop" on every segment after the first of a hop day,
	// shown in the separator above its park block; empty otherwise.
	HopLabel string
}

type itineraryDayView struct {
	ISO     string
	Heading string
	Resort  string
	// Segments are the day's park blocks, each with the items that happen
	// during it; Leftover holds the items that fit no segment (the whole
	// day when it has no park), rendered after the last segment.
	Segments []itinerarySegmentView
	Leftover []itineraryItemView
	IsToday  bool
	Weekday  string // "Tue"
	DateLbl  string // "Jan 6"
}

type addKindView struct{ Value, Label string }

type itineraryView struct {
	TripID        int64
	Name          string
	Range         string
	Days          []itineraryDayView
	LLOpens       string
	DiningTotal   int
	DiningBooked  int
	AddKinds      []addKindView
	HasDiningStat bool
	// TV layout: the grid is TVRows x TVCols, see tvGrid.
	TVDays, TVRows, TVCols int
}

var addKinds = []addKindView{
	{string(itinerary.KindPark), "Park"},
	{string(itinerary.KindDining), "Dining"},
	{string(itinerary.KindMeal), "Meal"},
	{string(itinerary.KindLightningLane), "Lightning Lane"},
	{string(itinerary.KindTransport), "Transport"},
	{string(itinerary.KindNote), "Note"},
}

func timeRange(it itinerary.Item) string {
	switch {
	case it.Start != nil && it.End != nil:
		return it.Start.Label() + " – " + it.End.Label()
	case it.Start != nil:
		return it.Start.Label()
	}
	return ""
}

func parkName(code string) string {
	if p, ok := itinerary.ParkByCode(code); ok {
		return p.Name
	}
	return code
}

func itemView(it itinerary.Item) itineraryItemView {
	v := itineraryItemView{
		ID: it.ID, Kind: string(it.Kind), Badge: addKindLabel(it.Kind),
		Time: timeRange(it), Summary: it.Summary(), Short: shortSummary(it), Notes: it.Notes,
		Bookable: canBook(it.Kind) && (it.Kind != itinerary.KindTransport || it.TransportMode == itinerary.ModePlane || it.Booked),
		Booked:   it.Booked,
		Rev:      it.UpdatedAt.UnixNano(),
	}
	var detail []string
	if (it.Kind == itinerary.KindDining || it.Kind == itinerary.KindLightningLane) && it.Park != "" {
		detail = append(detail, parkName(it.Park))
	}
	if it.Kind == itinerary.KindLightningLane && it.LLPass != "" {
		detail = append(detail, it.LLPass.Label())
	}
	if it.Kind == itinerary.KindDining && it.PartySize > 0 {
		detail = append(detail, fmt.Sprintf("Party of %d", it.PartySize))
	}
	if it.Confirmation != "" {
		detail = append(detail, "Conf. "+it.Confirmation)
	}
	if (it.Kind == itinerary.KindPark || it.Kind == itinerary.KindTransport) && it.Title != "" {
		detail = append(detail, it.Title)
	}
	v.Detail = strings.Join(detail, " · ")
	return v
}

// shortSummary is the label to show beside a kind badge: Summary minus a
// leading kind name the badge already states.
func shortSummary(it itinerary.Item) string {
	if it.Kind == itinerary.KindLightningLane && it.Title != "" {
		return it.Title
	}
	return it.Summary()
}

// canBook reports whether items of kind k can carry a booked state. The grid
// only offers the toggle on transport that is a flight (or already booked):
// a free monorail ride has nothing to book.
func canBook(k itinerary.Kind) bool {
	return k == itinerary.KindDining || k == itinerary.KindLightningLane || k == itinerary.KindTransport
}

func addKindLabel(k itinerary.Kind) string {
	for _, a := range addKinds {
		if a.Value == string(k) {
			return a.Label
		}
	}
	return k.Label()
}

func (h *handlers) buildItineraryView(ctx context.Context, t ledger.Trip) (itineraryView, error) {
	stays, err := h.store.ListStays(ctx, t.ID)
	if err != nil {
		return itineraryView{}, fmt.Errorf("listing stays for trip %d: %w", t.ID, err)
	}
	items, err := h.store.ListItineraryItems(ctx, t.ID)
	if err != nil {
		return itineraryView{}, fmt.Errorf("listing itinerary for trip %d: %w", t.ID, err)
	}
	spans := staySpans(stays)
	start, end := itinerary.DayRange(t.StartDate, t.EndDate, spans, items)
	v := itineraryView{TripID: t.ID, Name: t.Name, AddKinds: addKinds}
	if start.Year() == end.Year() {
		v.Range = start.Format("Jan 2") + " – " + end.Format("Jan 2, 2006")
	} else {
		v.Range = start.Format("Jan 2, 2006") + " – " + end.Format("Jan 2, 2006")
	}
	if opens, ok := itinerary.LightningLaneOpens(spans); ok {
		v.LLOpens = opens.Format("Jan 2, 2006")
	}
	for _, it := range items {
		if it.Kind == itinerary.KindDining {
			v.DiningTotal++
			if it.Booked {
				v.DiningBooked++
			}
		}
	}
	today := time.Now().Format(dayLayout)
	for _, d := range itinerary.BuildDays(start, end, spans, items) {
		dv := itineraryDayView{
			ISO: d.Date.Format(dayLayout), Heading: d.Date.Format("Mon, Jan 2"), Resort: d.Resort,
			Weekday: d.Date.Format("Mon"), DateLbl: d.Date.Format("Jan 2"),
		}
		dv.IsToday = dv.ISO == today
		segs, left := itinerary.Segments(d.Items)
		for _, sg := range segs {
			sv := itinerarySegmentView{Park: itemView(sg.Park)}
			for _, it := range sg.Items {
				sv.Items = append(sv.Items, itemView(it))
			}
			dv.Segments = append(dv.Segments, sv)
		}
		switch {
		case len(dv.Segments) == 1 && dv.Segments[0].Park.Time != "":
			dv.Segments[0].Label = "Partial day"
		case len(dv.Segments) == 1:
			dv.Segments[0].Label = "Full park day"
		default:
			for i := 1; i < len(dv.Segments); i++ {
				dv.Segments[i].HopLabel = "Park hop"
			}
		}
		for _, it := range left {
			dv.Leftover = append(dv.Leftover, itemView(it))
		}
		v.Days = append(v.Days, dv)
	}
	v.TVDays = len(v.Days)
	v.TVRows, v.TVCols = tvGrid(len(v.Days))
	return v, nil
}

// tvGrid lays n days out for the TV view so every day is visible at once:
// up to 7 days sit in a single row, 8-14 wrap into two rows and anything
// longer into three, each row holding ceil(n/rows) columns.
func tvGrid(n int) (rows, cols int) {
	switch {
	case n <= 7:
		rows = 1
	case n <= 14:
		rows = 2
	default:
		rows = 3
	}
	cols = (n + rows - 1) / rows
	if cols < 1 {
		cols = 1
	}
	return rows, cols
}

func staySpans(stays []ledger.TripStay) []itinerary.StaySpan {
	spans := make([]itinerary.StaySpan, 0, len(stays))
	for _, s := range stays {
		spans = append(spans, itinerary.StaySpan{Resort: s.Resort, CheckIn: s.CheckIn, CheckOut: s.CheckOut})
	}
	return spans
}

// ---------- form view ----------

type optionView struct{ Value, Label string }

type parkGroupView struct {
	Label string
	Parks []optionView
}

type itineraryFormView struct {
	TripID  int64
	ItemID  int64 // 0 = new item
	Kind    string
	Heading string // heading
	Err     string
	Day     string
	Start   string
	End     string
	Title   string
	Park    string
	Slot    string
	Source  string
	Pass    string
	Booked  bool
	Conf    string
	Party   string
	Mode    string
	Origin  string
	Dest    string
	Notes   string
	Kinds   []addKindView
	Groups  []parkGroupView
	Slots   []optionView
	Sources []optionView
	Passes  []optionView
	Modes   []optionView
	Titles  []string // datalist for the title field (dining / lightning lane)
	Places  []string // datalist for transport origin / destination
}

func (h *handlers) newFormView(ctx context.Context, tripID int64, it itinerary.Item) (itineraryFormView, error) {
	v := itineraryFormView{
		TripID: tripID, ItemID: it.ID, Kind: string(it.Kind),
		Day: it.Day.Format(dayLayout), Title: it.Title, Park: it.Park,
		Slot: string(it.MealSlot), Source: string(it.MealSource), Pass: string(it.LLPass),
		Booked: it.Booked, Conf: it.Confirmation, Mode: string(it.TransportMode),
		Origin: it.Origin, Dest: it.Destination, Notes: it.Notes, Kinds: addKinds,
	}
	if it.Day.IsZero() {
		v.Day = ""
	}
	if it.Start != nil {
		v.Start = it.Start.String()
	}
	if it.End != nil {
		v.End = it.End.String()
	}
	if it.PartySize > 0 {
		v.Party = strconv.Itoa(it.PartySize)
	}
	if it.ID == 0 {
		v.Heading = "Add " + strings.ToLower(addKindLabel(it.Kind))
	} else {
		v.Heading = "Edit " + strings.ToLower(addKindLabel(it.Kind))
	}
	var groups []parkGroupView
	for _, p := range itinerary.Parks() {
		label := p.Destination
		if label == "" {
			label = "Other"
		}
		if n := len(groups); n == 0 || groups[n-1].Label != label {
			groups = append(groups, parkGroupView{Label: label})
		}
		g := &groups[len(groups)-1]
		g.Parks = append(g.Parks, optionView{p.Code, p.Name})
	}
	v.Groups = groups
	for _, s := range itinerary.MealSlots() {
		v.Slots = append(v.Slots, optionView{string(s), s.Label()})
	}
	for _, s := range itinerary.MealSources() {
		v.Sources = append(v.Sources, optionView{string(s), s.Label()})
	}
	for _, s := range itinerary.LLPasses() {
		v.Passes = append(v.Passes, optionView{string(s), s.Label()})
	}
	for _, s := range itinerary.TransportModes() {
		v.Modes = append(v.Modes, optionView{string(s), s.Label()})
	}
	switch it.Kind {
	case itinerary.KindDining, itinerary.KindLightningLane:
		titles, err := h.store.ItineraryTitles(ctx, it.Kind)
		if err != nil {
			return v, err
		}
		v.Titles = titles
	case itinerary.KindTransport:
		stays, err := h.store.ListStays(ctx, tripID)
		if err != nil {
			return v, err
		}
		seen := map[string]bool{}
		var places []string
		for _, p := range itinerary.Parks() {
			if p.Destination != "" {
				places = append(places, p.Name)
				seen[p.Name] = true
			}
		}
		var resorts []string
		for _, s := range stays {
			if s.Resort != "" && !seen[s.Resort] {
				seen[s.Resort] = true
				resorts = append(resorts, s.Resort)
			}
		}
		sort.Strings(resorts)
		v.Places = append(resorts, places...)
	}
	return v, nil
}

// ---------- handlers ----------

func (h *handlers) itineraryTrip(w http.ResponseWriter, r *http.Request) (ledger.Trip, bool) {
	id, ok := tripID(w, r)
	if !ok {
		return ledger.Trip{}, false
	}
	return h.getTripOr404(w, r, id)
}

// itineraryItem resolves {iid} within the trip; an item of another trip is
// indistinguishable from a missing one (404).
func (h *handlers) itineraryItem(w http.ResponseWriter, r *http.Request, t ledger.Trip) (itinerary.Item, bool) {
	iid, err := strconv.ParseInt(r.PathValue("iid"), 10, 64)
	if err != nil {
		http.Error(w, "bad item id", http.StatusBadRequest)
		return itinerary.Item{}, false
	}
	it, err := h.store.GetItineraryItem(r.Context(), t.ID, iid)
	if err != nil {
		if errors.Is(err, ledger.ErrItineraryItemNotFound) {
			http.NotFound(w, r)
			return itinerary.Item{}, false
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return itinerary.Item{}, false
	}
	return it, true
}

// itineraryPage handles GET /trips/{id}/itinerary.
func (h *handlers) itineraryPage(w http.ResponseWriter, r *http.Request) {
	h.itineraryRender(w, r, "itinerary_page")
}

// itineraryDays handles GET /trips/{id}/itinerary/days: just the grid.
func (h *handlers) itineraryDays(w http.ResponseWriter, r *http.Request) {
	h.itineraryRender(w, r, "itinerary_days")
}

// itineraryTV handles GET /trips/{id}/tv: the read-only whole-trip grid for a
// living-room TV.
func (h *handlers) itineraryTV(w http.ResponseWriter, r *http.Request) {
	h.itineraryRender(w, r, "itinerary_tv_page")
}

// itineraryTVDays handles GET /trips/{id}/tv/days: just the live region.
func (h *handlers) itineraryTVDays(w http.ResponseWriter, r *http.Request) {
	h.itineraryRender(w, r, "itinerary_tv_days")
}

func (h *handlers) itineraryRender(w http.ResponseWriter, r *http.Request, tmpl string) {
	t, ok := h.itineraryTrip(w, r)
	if !ok {
		return
	}
	v, err := h.buildItineraryView(r.Context(), t)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, tmpl, v)
}

func (h *handlers) renderItemForm(w http.ResponseWriter, r *http.Request, tripID int64, it itinerary.Item, errMsg string, raw bool) {
	v, err := h.newFormView(r.Context(), tripID, it)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	v.Err = errMsg
	if raw {
		// Re-render after a rejected submit: show exactly what was typed,
		// including values that failed to parse into the item.
		f := r.PostForm
		v.Day, v.Start, v.End, v.Party = f.Get("day"), f.Get("start"), f.Get("end"), f.Get("party_size")
	}
	h.render(w, "itinerary_form", v)
}

// itineraryNewForm handles GET /trips/{id}/itinerary/items/new?day=&kind=.
func (h *handlers) itineraryNewForm(w http.ResponseWriter, r *http.Request) {
	t, ok := h.itineraryTrip(w, r)
	if !ok {
		return
	}
	day, err := time.Parse(dayLayout, r.URL.Query().Get("day"))
	if err != nil {
		http.Error(w, "bad day", http.StatusBadRequest)
		return
	}
	kind := itinerary.Kind(r.URL.Query().Get("kind"))
	if !kind.Valid() {
		http.Error(w, "bad kind", http.StatusBadRequest)
		return
	}
	// Switching kind in the add form re-requests this endpoint; carry over
	// the fields every kind shares so nothing already typed is lost. Times
	// that do not parse are dropped rather than failing the switch.
	q := r.URL.Query()
	it := itinerary.Item{Kind: kind, Day: day, Title: q.Get("title"), Notes: q.Get("notes")}
	if s := strings.TrimSpace(q.Get("start")); s != "" {
		if tod, err := itinerary.ParseTimeOfDay(s); err == nil {
			it.Start = &tod
		}
	}
	if s := strings.TrimSpace(q.Get("end")); s != "" {
		if tod, err := itinerary.ParseTimeOfDay(s); err == nil {
			it.End = &tod
		}
	}
	h.renderItemForm(w, r, t.ID, it, "", false)
}

// itineraryEditForm handles GET /trips/{id}/itinerary/items/{iid}/edit.
func (h *handlers) itineraryEditForm(w http.ResponseWriter, r *http.Request) {
	t, ok := h.itineraryTrip(w, r)
	if !ok {
		return
	}
	it, ok := h.itineraryItem(w, r, t)
	if !ok {
		return
	}
	h.renderItemForm(w, r, t.ID, it, "", false)
}

// itinerarySaved is the success response for every mutation: close the panel
// (the swap target) and tell the client to refresh the grid, then wake the
// other clients watching this trip.
func (h *handlers) itinerarySaved(w http.ResponseWriter, r *http.Request, tripID int64) {
	h.hub.publish(tripID)
	w.Header().Set("HX-Trigger", itineraryChangedEvent)
	h.render(w, "panel_empty", nil)
}

// itinerarySave is the shared create/update path. Rejected submissions
// (parse or validation errors) re-render the form in the panel with the
// user's values and the message, status 200: htmx does not swap 4xx
// responses and the app's existing convention is 200-with-inline-error.
func (h *handlers) itinerarySave(w http.ResponseWriter, r *http.Request, t ledger.Trip, existing *itinerary.Item) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if existing != nil {
		r.PostForm.Set("kind", string(existing.Kind)) // kind is fixed when editing
	}
	it, err := parseItineraryForm(r)
	if existing != nil {
		it.ID = existing.ID
	}
	it.TripID = t.ID
	if err != nil {
		h.renderItemForm(w, r, t.ID, it, err.Error(), true)
		return
	}
	if existing == nil {
		_, err = h.store.AddItineraryItem(r.Context(), it)
	} else {
		err = h.store.UpdateItineraryItem(r.Context(), it)
	}
	var verr *ledger.ValidationError
	switch {
	case errors.As(err, &verr):
		h.renderItemForm(w, r, t.ID, it, verr.Msg, true)
	case errors.Is(err, ledger.ErrItineraryItemNotFound):
		http.NotFound(w, r)
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	default:
		h.itinerarySaved(w, r, t.ID)
	}
}

// itineraryCreate handles POST /trips/{id}/itinerary/items.
func (h *handlers) itineraryCreate(w http.ResponseWriter, r *http.Request) {
	t, ok := h.itineraryTrip(w, r)
	if !ok {
		return
	}
	h.itinerarySave(w, r, t, nil)
}

// itineraryUpdate handles POST /trips/{id}/itinerary/items/{iid}.
func (h *handlers) itineraryUpdate(w http.ResponseWriter, r *http.Request) {
	t, ok := h.itineraryTrip(w, r)
	if !ok {
		return
	}
	existing, ok := h.itineraryItem(w, r, t)
	if !ok {
		return
	}
	h.itinerarySave(w, r, t, &existing)
}

// itineraryDelete handles DELETE /trips/{id}/itinerary/items/{iid}.
func (h *handlers) itineraryDelete(w http.ResponseWriter, r *http.Request) {
	t, ok := h.itineraryTrip(w, r)
	if !ok {
		return
	}
	it, ok := h.itineraryItem(w, r, t)
	if !ok {
		return
	}
	if err := h.store.DeleteItineraryItem(r.Context(), t.ID, it.ID); err != nil {
		if errors.Is(err, ledger.ErrItineraryItemNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.itinerarySaved(w, r, t.ID)
}

// itineraryToggleBooked handles POST /trips/{id}/itinerary/items/{iid}/booked
// (form field booked=true|false). Only dining, Lightning Lane and transport items have a
// booked state. The grid button swaps nothing; it relies on HX-Trigger.
func (h *handlers) itineraryToggleBooked(w http.ResponseWriter, r *http.Request) {
	t, ok := h.itineraryTrip(w, r)
	if !ok {
		return
	}
	it, ok := h.itineraryItem(w, r, t)
	if !ok {
		return
	}
	if !canBook(it.Kind) {
		http.Error(w, "only dining, Lightning Lane and transport items can be booked", http.StatusBadRequest)
		return
	}
	booked, err := strconv.ParseBool(r.FormValue("booked"))
	if err != nil {
		http.Error(w, "booked must be true or false", http.StatusBadRequest)
		return
	}
	if err := h.store.SetItineraryItemBooked(r.Context(), t.ID, it.ID, booked); err != nil {
		if errors.Is(err, ledger.ErrItineraryItemNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.hub.publish(t.ID)
	w.Header().Set("HX-Trigger", itineraryChangedEvent)
	w.WriteHeader(http.StatusOK)
}

// itineraryEvents handles GET /trips/{id}/itinerary/events, a Server-Sent
// Events stream that emits "event: itinerary" whenever any client mutates
// this trip's itinerary. It goes through the same auth middleware as every
// other route (it is deliberately not in isAuthExempt).
func (h *handlers) itineraryEvents(w http.ResponseWriter, r *http.Request) {
	t, ok := h.itineraryTrip(w, r)
	if !ok {
		return
	}
	rc := http.NewResponseController(w)
	// The server-wide timeouts (cmd/server/main.go) suit request/response
	// cycles and would kill this stream: clear both deadlines for this
	// connection only. A read deadline matters too: when it fires, net/http's
	// background reader cancels the request context.
	for _, set := range []func(time.Time) error{rc.SetWriteDeadline, rc.SetReadDeadline} {
		if err := set(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	ch, cancel := h.hub.subscribe(t.ID)
	defer cancel()

	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream")
	hdr.Set("Cache-Control", "no-cache")
	hdr.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	send := func(s string) bool {
		if _, err := fmt.Fprint(w, s); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send(": connected\n\n") {
		return
	}
	interval := h.sseHeartbeat
	if interval <= 0 {
		interval = defaultSSEHeartbeat
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if !send("event: itinerary\ndata: changed\n\n") {
				return
			}
		case <-tick.C:
			if !send(": ping\n\n") {
				return
			}
		}
	}
}
