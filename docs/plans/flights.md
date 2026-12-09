# Flights: options, price history, purchase

## Goal

Per trip, record flight options found while shopping different airlines,
re-record their prices over time cheaply, compare options by latest price
and times, mark the one bought, and push it onto the itinerary.

## Model

- **flight_option** — one candidate itinerary for a trip: airline, fare
  class, party size, optional label/notes/booking URL. Outbound + return legs
  live on it; a one-way is an option with only one direction filled.
  Purchase state lives here too: `purchased_at`, `paid_cents`,
  `confirmation`. At most one purchased option per trip (partial unique
  index). Purchasing archives nothing physically; others render dimmed.
- **flight_leg** — `direction` ('out' | 'return'), `seq` (for connections),
  flight number, origin/destination airport codes, depart/arrive local
  date+time. Stops = legs in a direction − 1.
- **flight_price** — `observed_at` (timestamptz, default now, editable
  date in the form) + `total_cents` (party total, per the user's choice).
  Append-only history; deletable for typos.

Tables singular, FK `trip(id) ON DELETE CASCADE`, goose migration 00007,
sqlc queries in `internal/ledger/queries/flights.sql`, `make sqlc` output
committed.

Pure domain package `internal/flight` (like `internal/itinerary`):
validation/normalization, and the comparison math — latest, previous,
change since previous, first, min/max seen, per-person
(total / party size), total duration and stops per direction.

## Web (built)

Routes (all under `/trips/{id}/flights`, handlers in
`internal/web/flight_handlers.go`, templates in `templates/flights.html`):

| Route | Purpose |
| --- | --- |
| `GET  ` | page; `?sort=price` (default) `\|departure\|duration` |
| `GET  /table` | just the table fragment (refreshed on `flights-changed`) |
| `GET  /new`, `POST ` | add-option form (panel) / create |
| `GET  /legs/new?dir=out\|return` | one blank leg row ("Add connection") |
| `GET  /{oid}` | detail panel: legs, price history, record-with-date, purchase |
| `GET  /{oid}/edit`, `POST /{oid}`, `DELETE /{oid}` | edit / update / delete |
| `POST /{oid}/prices` | quick price record (swaps `#flights-table`; `from=panel` swaps the panel) |
| `DELETE /{oid}/prices/{pid}` | delete a price |
| `POST /{oid}/purchase`, `POST /{oid}/unpurchase` | mark / unmark bought |

- Linked from the trip header ("Flights") and a trip-page summary line:
  "Flights: Delta $512.25 paid" or "Flights: from $300.00 (latest)".
- Comparison table: airline + fare class (+ label), outbound/return
  summaries (date, times, route, stops, duration), latest total and
  per-person, change since previous check (green ▼ / red ▲), lowest seen,
  "checked X ago", server-rendered SVG sparkline (`newSparkline`, fixed
  100x28 viewBox; one price draws a dot). Purchased row is highlighted and
  the others dimmed.
- Quick record: inline price field + Record per row (htmx POST, swaps the
  whole table so sort order stays right). Detail panel adds an observed
  date.
- Option form: legs are parallel arrays (`leg_dir[]`, `leg_origin[]`, ...);
  blank legs are skipped so a one-way just leaves Return empty. Party size
  defaults to the newest existing option's. Initial price is create-only.
  Errors re-render the form with typed values (status 200).
- Mutations send `HX-Trigger: flights-changed` (table refresh). Anything
  that adds, removes or rebuilds itinerary items (purchase with "Add to
  itinerary", unpurchase, editing/deleting a purchased option) also
  publishes to the itinerary hub, so open itinerary/TV pages refresh.
- Itinerary: transport items accept booked + confirmation + a
  "Flight / details" title; the grid shows the booked toggle on flights (or
  already-booked transport) and the title in the detail line. Mode label
  for `plane` is "Flight".

Not built: sorting by clicking column headers (sort links above the
table instead), per-leg time-zone-aware durations (see `internal/flight`).
