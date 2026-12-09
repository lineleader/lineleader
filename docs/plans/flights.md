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

## Web

- `GET /trips/{id}/flights` — page linked from the trip header next to
  Itinerary.
- Comparison table, sorted by latest price (toggle: departure time, total
  travel time): airline + fare class, out/return times and stops, latest
  total and per-person, Δ vs previous check (green down / red up), lowest
  seen, last checked age, inline SVG sparkline of price history (server-
  rendered, no JS lib).
- **Quick add price**: each row has an inline price input + "Record" button
  (htmx POST, swaps the row) — the main fast path when re-checking prices.
- Option add/edit form (htmx panel): option fields + dynamic legs.
- Option detail expands to full price history with delete.
- **Mark purchased**: paid amount (prefilled with latest price) +
  confirmation. Option creates itinerary `transport` items, mode `plane`
  (new TransportMode, migration widens the CHECK), one per leg on its
  depart day, start/end time, origin→destination, title "DL 1234",
  booked=true, confirmation. Unpurchase removes those items (link table
  `flight_leg_itinerary_item`, cascade).
- Trip page shows the purchased flight cost (or cheapest latest price as
  "est.") in its header area.
