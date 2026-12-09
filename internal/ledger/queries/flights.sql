-- name: InsertFlightOption :one
INSERT INTO flight_option (trip_id, airline, fare_class, party_size, label, booking_url, notes)
VALUES (@trip_id, @airline, @fare_class, @party_size, @label, @booking_url, @notes)
RETURNING id;

-- name: UpdateFlightOption :execrows
UPDATE flight_option
SET airline = @airline, fare_class = @fare_class, party_size = @party_size,
    label = @label, booking_url = @booking_url, notes = @notes, updated_at = now()
WHERE id = @id AND trip_id = @trip_id;

-- name: DeleteFlightOption :execrows
DELETE FROM flight_option WHERE id = @id AND trip_id = @trip_id;

-- name: GetFlightOption :one
SELECT id, trip_id, airline, fare_class, party_size, label, booking_url, notes,
       purchased_at, paid_cents, confirmation, updated_at
FROM flight_option
WHERE id = @id AND trip_id = @trip_id;

-- name: ListFlightOptions :many
SELECT id, trip_id, airline, fare_class, party_size, label, booking_url, notes,
       purchased_at, paid_cents, confirmation, updated_at
FROM flight_option
WHERE trip_id = $1
ORDER BY id;

-- name: InsertFlightLeg :one
INSERT INTO flight_leg (option_id, direction, seq, flight_number, origin, destination, depart_at, arrive_at)
VALUES (@option_id, @direction, @seq, @flight_number, @origin, @destination, @depart_at, @arrive_at)
RETURNING id;

-- name: DeleteFlightLegs :exec
DELETE FROM flight_leg WHERE option_id = $1;

-- name: ListFlightLegsByTrip :many
SELECT l.id, l.option_id, l.direction, l.seq, l.flight_number, l.origin, l.destination, l.depart_at, l.arrive_at
FROM flight_leg l
JOIN flight_option o ON o.id = l.option_id
WHERE o.trip_id = $1
ORDER BY l.option_id, l.direction DESC, l.seq;

-- name: ListFlightPricesByTrip :many
SELECT p.id, p.option_id, p.observed_at, p.total_cents
FROM flight_price p
JOIN flight_option o ON o.id = p.option_id
WHERE o.trip_id = $1
ORDER BY p.option_id, p.observed_at, p.id;

-- name: InsertFlightPrice :one
INSERT INTO flight_price (option_id, observed_at, total_cents)
SELECT o.id, @observed_at, @total_cents
FROM flight_option o
WHERE o.id = @option_id AND o.trip_id = @trip_id
RETURNING id;

-- name: DeleteFlightPrice :execrows
DELETE FROM flight_price p
USING flight_option o
WHERE p.id = @id AND p.option_id = o.id AND o.id = @option_id AND o.trip_id = @trip_id;

-- name: SetFlightPurchase :execrows
UPDATE flight_option
SET purchased_at = @purchased_at, paid_cents = @paid_cents, confirmation = @confirmation, updated_at = now()
WHERE id = @id AND trip_id = @trip_id;

-- name: ClearFlightPurchase :execrows
UPDATE flight_option
SET purchased_at = NULL, paid_cents = NULL, confirmation = '', updated_at = now()
WHERE id = @id AND trip_id = @trip_id;

-- name: InsertFlightLegItem :exec
INSERT INTO flight_leg_itinerary_item (leg_id, item_id) VALUES (@leg_id, @item_id);

-- name: CountFlightOptionItems :one
SELECT count(*) FROM flight_leg_itinerary_item li
JOIN flight_leg l ON l.id = li.leg_id
WHERE l.option_id = $1;

-- name: DeleteFlightOptionItems :exec
DELETE FROM itinerary_item
WHERE trip_id = @trip_id
  AND id IN (
    SELECT li.item_id FROM flight_leg_itinerary_item li
    JOIN flight_leg l ON l.id = li.leg_id
    WHERE l.option_id = @option_id
  );
