package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lineleader/lineleader/internal/flight"
	"github.com/lineleader/lineleader/internal/ledger"
)

// flightsChangedEvent is the HX-Trigger event every flight mutation sends
// back. #flights-table re-fetches itself on it, so the panel forms never
// need to know how to redraw the table.
const flightsChangedEvent = "flights-changed"

// ---------- view models ----------

type sortOptView struct {
	Value, Label string
	Active       bool
}

type flightsView struct {
	TripID       int64
	Name         string
	Sort         string
	SortOpts     []sortOptView
	Rows         []flightRowView
	AnyPurchased bool
	Err          string
}

func sortKeyLabel(k flight.SortKey) string {
	switch k {
	case flight.SortDeparture:
		return "Departure"
	case flight.SortDuration:
		return "Travel time"
	}
	return "Price"
}

func parseSortKey(s string) flight.SortKey {
	for _, k := range flight.SortKeys() {
		if string(k) == s {
			return k
		}
	}
	return flight.SortPrice
}

func (h *handlers) buildFlightsView(ctx context.Context, t ledger.Trip, sortParam, errMsg string) (flightsView, error) {
	opts, err := h.store.ListFlightOptions(ctx, t.ID)
	if err != nil {
		return flightsView{}, fmt.Errorf("listing flights for trip %d: %w", t.ID, err)
	}
	key := parseSortKey(sortParam)
	flight.Sort(opts, key)
	v := flightsView{TripID: t.ID, Name: t.Name, Sort: string(key), Err: errMsg}
	for _, k := range flight.SortKeys() {
		v.SortOpts = append(v.SortOpts, sortOptView{string(k), sortKeyLabel(k), k == key})
	}
	for _, o := range opts {
		if o.Purchased() {
			v.AnyPurchased = true
		}
	}
	now := time.Now()
	for _, o := range opts {
		v.Rows = append(v.Rows, buildFlightRow(o, v.AnyPurchased, now))
	}
	return v, nil
}

// ---------- shared plumbing ----------

func (h *handlers) flightTrip(w http.ResponseWriter, r *http.Request) (ledger.Trip, bool) {
	return h.itineraryTrip(w, r)
}

// flightOption resolves {oid} within the trip; one of another trip is a 404.
func (h *handlers) flightOption(w http.ResponseWriter, r *http.Request, t ledger.Trip) (flight.Option, bool) {
	oid, err := strconv.ParseInt(r.PathValue("oid"), 10, 64)
	if err != nil {
		http.Error(w, "bad option id", http.StatusBadRequest)
		return flight.Option{}, false
	}
	o, err := h.store.GetFlightOption(r.Context(), t.ID, oid)
	if err != nil {
		h.flightFail(w, r, err)
		return flight.Option{}, false
	}
	return o, true
}

// flightFail maps a store error that is not a ValidationError to a response.
func (h *handlers) flightFail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ledger.ErrFlightOptionNotFound) {
		http.NotFound(w, r)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

// flightSaved is the success response for panel mutations: close the panel
// and have the table redraw. touchesItinerary also wakes itinerary clients.
func (h *handlers) flightSaved(w http.ResponseWriter, tripID int64, touchesItinerary bool) {
	if touchesItinerary {
		h.hub.publish(tripID)
	}
	w.Header().Set("HX-Trigger", flightsChangedEvent)
	h.render(w, "panel_empty", nil)
}

// ---------- pages and fragments ----------

// flightsPage handles GET /trips/{id}/flights?sort=price|departure|duration.
func (h *handlers) flightsPage(w http.ResponseWriter, r *http.Request) {
	h.flightsRender(w, r, "flights_page")
}

// flightsTable handles GET /trips/{id}/flights/table: just the table.
func (h *handlers) flightsTable(w http.ResponseWriter, r *http.Request) {
	h.flightsRender(w, r, "flights_table")
}

func (h *handlers) flightsRender(w http.ResponseWriter, r *http.Request, tmpl string) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	v, err := h.buildFlightsView(r.Context(), t, r.URL.Query().Get("sort"), "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, tmpl, v)
}

func (h *handlers) renderFlightsTable(w http.ResponseWriter, r *http.Request, t ledger.Trip, sort, errMsg string) {
	v, err := h.buildFlightsView(r.Context(), t, sort, errMsg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, "flights_table", v)
}

// ---------- option form ----------

type flightFormView struct {
	TripID   int64
	OptionID int64 // 0 = new
	Heading  string
	Err      string
	F        flightForm
	Fares    []optionView
	Out, Ret []legForm
}

// tripLegDates are the trip's dates (legDateLayout, "" when unknown) used to
// prefill blank leg rows.
func tripLegDates(t ledger.Trip) (start, end string) {
	if !t.StartDate.IsZero() {
		start = t.StartDate.Format(legDateLayout)
	}
	if !t.EndDate.IsZero() {
		end = t.EndDate.Format(legDateLayout)
	}
	return start, end
}

// blankLeg is an empty leg row heading dir, dated on the trip's start (out)
// or end (return) when known.
func blankLeg(t ledger.Trip, dir flight.Direction) legForm {
	start, end := tripLegDates(t)
	date := start
	if dir == flight.DirReturn {
		date = end
	}
	return legForm{Dir: string(dir), DepartDate: date, ArriveDate: date}
}

func (h *handlers) renderFlightForm(w http.ResponseWriter, t ledger.Trip, optionID int64, f flightForm, errMsg string) {
	tripID := t.ID
	v := flightFormView{TripID: tripID, OptionID: optionID, Err: errMsg, F: f, Heading: "Add flight option"}
	if optionID != 0 {
		v.Heading = "Edit flight option"
	}
	for _, c := range flight.FareClasses() {
		v.Fares = append(v.Fares, optionView{string(c), c.Label()})
	}
	for _, l := range f.Legs {
		if l.Dir == string(flight.DirReturn) {
			v.Ret = append(v.Ret, l)
		} else {
			l.Dir = string(flight.DirOut)
			v.Out = append(v.Out, l)
		}
	}
	if len(v.Out) == 0 {
		v.Out = []legForm{blankLeg(t, flight.DirOut)}
	}
	if len(v.Ret) == 0 {
		v.Ret = []legForm{blankLeg(t, flight.DirReturn)}
	}
	h.render(w, "flight_form", v)
}

// flightNewForm handles GET /trips/{id}/flights/new.
func (h *handlers) flightNewForm(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	party := 1
	if opts, err := h.store.ListFlightOptions(r.Context(), t.ID); err == nil && len(opts) > 0 {
		party = opts[len(opts)-1].PartySize
	}
	h.renderFlightForm(w, t, 0, flightForm{Party: strconv.Itoa(party)}, "")
}

// flightEditForm handles GET /trips/{id}/flights/{oid}/edit.
func (h *handlers) flightEditForm(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	o, ok := h.flightOption(w, r, t)
	if !ok {
		return
	}
	h.renderFlightForm(w, t, o.ID, formFromOption(o), "")
}

// flightLegRow handles GET /trips/{id}/flights/legs/new?dir=out|return: one
// blank leg row, appended into the form by the "Add connection" button.
func (h *handlers) flightLegRow(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	dir := flight.Direction(r.URL.Query().Get("dir"))
	if !dir.Valid() {
		http.Error(w, "bad direction", http.StatusBadRequest)
		return
	}
	h.render(w, "flight_leg_row", blankLeg(t, dir))
}

// flightSave is the shared create/update path. Rejected submissions re-render
// the form with the typed values (status 200, like the itinerary form).
func (h *handlers) flightSave(w http.ResponseWriter, r *http.Request, t ledger.Trip, existing *flight.Option) {
	ff := parseFlightForm(r)
	var optionID int64
	if existing != nil {
		optionID = existing.ID
	}
	o, price, hasPrice, err := ff.option()
	if err != nil {
		h.renderFlightForm(w, t, optionID, ff, err.Error())
		return
	}
	o.TripID = t.ID
	ctx := r.Context()
	if existing == nil {
		var id int64
		if id, err = h.store.CreateFlightOption(ctx, o); err == nil && hasPrice {
			_, err = h.store.RecordFlightPrice(ctx, t.ID, id, time.Time{}, price)
		}
	} else {
		o.ID = existing.ID
		err = h.store.UpdateFlightOption(ctx, o)
	}
	var verr *ledger.ValidationError
	switch {
	case errors.As(err, &verr):
		h.renderFlightForm(w, t, optionID, ff, verr.Msg)
	case err != nil:
		h.flightFail(w, r, err)
	default:
		h.flightSaved(w, t.ID, existing != nil && existing.Purchased())
	}
}

// flightCreate handles POST /trips/{id}/flights.
func (h *handlers) flightCreate(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	h.flightSave(w, r, t, nil)
}

// flightUpdate handles POST /trips/{id}/flights/{oid}.
func (h *handlers) flightUpdate(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	o, ok := h.flightOption(w, r, t)
	if !ok {
		return
	}
	h.flightSave(w, r, t, &o)
}

// flightDelete handles DELETE /trips/{id}/flights/{oid}.
func (h *handlers) flightDelete(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	o, ok := h.flightOption(w, r, t)
	if !ok {
		return
	}
	if err := h.store.DeleteFlightOption(r.Context(), t.ID, o.ID); err != nil {
		h.flightFail(w, r, err)
		return
	}
	h.flightSaved(w, t.ID, o.Purchased())
}

// ---------- detail panel, prices, purchase ----------

type flightDetailView struct {
	TripID    int64
	Row       flightRowView
	Err       string
	PaidInput string
	Conf      string
	AddItin   bool
	Today     string
}

func (h *handlers) renderFlightDetail(w http.ResponseWriter, tripID int64, o flight.Option, errMsg, paid, conf string, addItin bool) {
	row := buildFlightRow(o, false, time.Now())
	if paid == "" {
		paid = row.LatestInput
	}
	h.render(w, "flight_detail", flightDetailView{
		TripID: tripID, Row: row, Err: errMsg, PaidInput: paid, Conf: conf, AddItin: addItin,
		Today: time.Now().Format(dayLayout),
	})
}

// flightDetail handles GET /trips/{id}/flights/{oid}.
func (h *handlers) flightDetail(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	o, ok := h.flightOption(w, r, t)
	if !ok {
		return
	}
	h.renderFlightDetail(w, t.ID, o, "", "", "", true)
}

// flightRecordPrice handles POST /trips/{id}/flights/{oid}/prices. From the
// table's quick form it answers with the refreshed table; from the detail
// panel (from=panel) with the refreshed panel plus a table-refresh trigger.
func (h *handlers) flightRecordPrice(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	o, ok := h.flightOption(w, r, t)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	fromPanel := r.PostForm.Get("from") == "panel"
	fail := func(msg string) {
		if fromPanel {
			h.renderFlightDetail(w, t.ID, o, msg, "", "", true)
		} else {
			h.renderFlightsTable(w, r, t, r.PostForm.Get("sort"), msg)
		}
	}
	cents, err := parseDollars(r.PostForm.Get("price"))
	if err != nil {
		fail(err.Error())
		return
	}
	observed := time.Now()
	if d := strings.TrimSpace(r.PostForm.Get("observed")); d != "" {
		day, err := time.Parse(dayLayout, d)
		if err != nil {
			fail("The date must look like 2026-12-09.")
			return
		}
		if day.Format(dayLayout) != observed.Format(dayLayout) {
			observed = time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, time.Local)
		}
	}
	if _, err := h.store.RecordFlightPrice(r.Context(), t.ID, o.ID, observed, cents); err != nil {
		var verr *ledger.ValidationError
		if errors.As(err, &verr) {
			fail(verr.Msg)
			return
		}
		h.flightFail(w, r, err)
		return
	}
	if fromPanel {
		h.flightPanelAfterChange(w, r, t, o.ID)
		return
	}
	h.renderFlightsTable(w, r, t, r.PostForm.Get("sort"), "")
}

// flightPanelAfterChange re-renders the (re-fetched) detail panel and tells
// the table to refresh.
func (h *handlers) flightPanelAfterChange(w http.ResponseWriter, r *http.Request, t ledger.Trip, optionID int64) {
	o, err := h.store.GetFlightOption(r.Context(), t.ID, optionID)
	if err != nil {
		h.flightFail(w, r, err)
		return
	}
	w.Header().Set("HX-Trigger", flightsChangedEvent)
	h.renderFlightDetail(w, t.ID, o, "", "", "", true)
}

// flightDeletePrice handles DELETE /trips/{id}/flights/{oid}/prices/{pid}.
func (h *handlers) flightDeletePrice(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	o, ok := h.flightOption(w, r, t)
	if !ok {
		return
	}
	pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil {
		http.Error(w, "bad price id", http.StatusBadRequest)
		return
	}
	if err := h.store.DeleteFlightPrice(r.Context(), t.ID, o.ID, pid); err != nil {
		h.flightFail(w, r, err)
		return
	}
	h.flightPanelAfterChange(w, r, t, o.ID)
}

// flightPurchase handles POST /trips/{id}/flights/{oid}/purchase.
func (h *handlers) flightPurchase(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	o, ok := h.flightOption(w, r, t)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	f := r.PostForm
	paidIn, conf := f.Get("paid"), strings.TrimSpace(f.Get("confirmation"))
	addItin := f.Get("add_to_itinerary") != ""
	paid, err := parseDollars(paidIn)
	if err != nil {
		h.renderFlightDetail(w, t.ID, o, "The paid amount must be a dollar amount like 412.50.", paidIn, conf, addItin)
		return
	}
	err = h.store.PurchaseFlightOption(r.Context(), t.ID, o.ID, paid, conf, addItin)
	var verr *ledger.ValidationError
	switch {
	case errors.As(err, &verr):
		h.renderFlightDetail(w, t.ID, o, verr.Msg, paidIn, conf, addItin)
	case err != nil:
		h.flightFail(w, r, err)
	default:
		h.flightSaved(w, t.ID, addItin)
	}
}

// flightUnpurchase handles POST /trips/{id}/flights/{oid}/unpurchase.
func (h *handlers) flightUnpurchase(w http.ResponseWriter, r *http.Request) {
	t, ok := h.flightTrip(w, r)
	if !ok {
		return
	}
	o, ok := h.flightOption(w, r, t)
	if !ok {
		return
	}
	if err := h.store.UnpurchaseFlightOption(r.Context(), t.ID, o.ID); err != nil {
		h.flightFail(w, r, err)
		return
	}
	h.flightSaved(w, t.ID, true)
}

// ---------- trip page summary ----------

// flightsSummary is the one-line flights status on the trip page. Empty
// when the trip has no purchase and no priced option.
func flightsSummary(opts []flight.Option) string {
	var cheapest *int64
	for _, o := range opts {
		if o.Purchased() && o.PaidCents != nil {
			return fmt.Sprintf("Flights: %s %s paid", o.Airline, ledger.FormatUSD(ledger.Cents(*o.PaidCents)))
		}
		if p, ok := o.Latest(); ok && (cheapest == nil || p.TotalCents < *cheapest) {
			c := p.TotalCents
			cheapest = &c
		}
	}
	if cheapest == nil {
		return ""
	}
	return fmt.Sprintf("Flights: from %s (latest)", ledger.FormatUSD(ledger.Cents(*cheapest)))
}
