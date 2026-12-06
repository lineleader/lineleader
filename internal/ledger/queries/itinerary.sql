-- name: InsertItineraryItem :one
INSERT INTO itinerary_item (
    trip_id, day, kind, start_time, end_time, title, park, meal_slot, meal_source, ll_pass,
    booked, confirmation, party_size, transport_mode, origin, destination, notes
) VALUES (
    @trip_id, @day, @kind,
    sqlc.narg('start_time')::text::time, sqlc.narg('end_time')::text::time,
    @title, @park, @meal_slot, @meal_source, @ll_pass,
    @booked, @confirmation, @party_size, @transport_mode, @origin, @destination, @notes
)
RETURNING id;

-- name: UpdateItineraryItem :execrows
UPDATE itinerary_item
SET day = @day, kind = @kind,
    start_time = sqlc.narg('start_time')::text::time, end_time = sqlc.narg('end_time')::text::time,
    title = @title, park = @park, meal_slot = @meal_slot, meal_source = @meal_source, ll_pass = @ll_pass,
    booked = @booked, confirmation = @confirmation, party_size = @party_size,
    transport_mode = @transport_mode, origin = @origin, destination = @destination, notes = @notes,
    updated_at = now()
WHERE id = @id AND trip_id = @trip_id;

-- name: SetItineraryItemBooked :execrows
UPDATE itinerary_item SET booked = @booked, updated_at = now()
WHERE id = @id AND trip_id = @trip_id;

-- name: DeleteItineraryItem :execrows
DELETE FROM itinerary_item WHERE id = @id AND trip_id = @trip_id;

-- name: GetItineraryItem :one
SELECT id, trip_id, day, kind, COALESCE(to_char(start_time, 'HH24:MI'), '')::text AS start_text, COALESCE(to_char(end_time, 'HH24:MI'), '')::text AS end_text,
       title, park, meal_slot, meal_source, ll_pass, booked, confirmation, party_size,
       transport_mode, origin, destination, notes, updated_at
FROM itinerary_item
WHERE id = @id AND trip_id = @trip_id;

-- name: ListItineraryItems :many
SELECT id, trip_id, day, kind, COALESCE(to_char(start_time, 'HH24:MI'), '')::text AS start_text, COALESCE(to_char(end_time, 'HH24:MI'), '')::text AS end_text,
       title, park, meal_slot, meal_source, ll_pass, booked, confirmation, party_size,
       transport_mode, origin, destination, notes, updated_at
FROM itinerary_item
WHERE trip_id = $1
ORDER BY day, id;

-- name: ListItineraryTitles :many
SELECT DISTINCT title FROM itinerary_item
WHERE kind = $1 AND title <> ''
ORDER BY title;
