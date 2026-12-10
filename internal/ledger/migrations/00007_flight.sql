-- +goose Up
-- +goose StatementBegin

-- FlightOption is one candidate flight itinerary a trip is shopping for.
-- Outbound and return legs hang off it (flight_leg); a one-way option simply
-- has legs in one direction. Prices are an append-only history
-- (flight_price). Purchase state lives on the option itself, and at most one
-- option per trip may be purchased (partial unique index below).
-- Validation lives in internal/flight; the CHECKs only pin enum columns.
CREATE TABLE flight_option (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    trip_id      BIGINT      NOT NULL REFERENCES trip(id) ON DELETE CASCADE,
    airline      TEXT        NOT NULL,
    fare_class   TEXT        NOT NULL DEFAULT '',
    party_size   INTEGER     NOT NULL DEFAULT 1 CHECK (party_size >= 1),
    label        TEXT        NOT NULL DEFAULT '',
    booking_url  TEXT        NOT NULL DEFAULT '',
    notes        TEXT        NOT NULL DEFAULT '',
    purchased_at TIMESTAMPTZ,
    paid_cents   BIGINT      CHECK (paid_cents IS NULL OR paid_cents >= 0),
    confirmation TEXT        NOT NULL DEFAULT '',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (fare_class IN ('', 'basic', 'main', 'comfort', 'premium', 'business', 'first'))
);

CREATE INDEX idx_flight_option_trip ON flight_option(trip_id, id);

-- One purchased option per trip.
CREATE UNIQUE INDEX uq_flight_option_trip_purchased
    ON flight_option(trip_id) WHERE purchased_at IS NOT NULL;

-- FlightLeg is one segment. depart_at/arrive_at are local wall-clock at the
-- respective airport (TIMESTAMP without zone, by design).
CREATE TABLE flight_leg (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    option_id     BIGINT    NOT NULL REFERENCES flight_option(id) ON DELETE CASCADE,
    direction     TEXT      NOT NULL CHECK (direction IN ('out', 'return')),
    seq           INTEGER   NOT NULL CHECK (seq >= 1),
    flight_number TEXT      NOT NULL DEFAULT '',
    origin        TEXT      NOT NULL,
    destination   TEXT      NOT NULL,
    depart_at     TIMESTAMP NOT NULL,
    arrive_at     TIMESTAMP NOT NULL,
    UNIQUE (option_id, direction, seq)
);

-- FlightPrice is one observation of an option's party-total price.
CREATE TABLE flight_price (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    option_id   BIGINT      NOT NULL REFERENCES flight_option(id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    total_cents BIGINT      NOT NULL CHECK (total_cents >= 0)
);

CREATE INDEX idx_flight_price_option ON flight_price(option_id, observed_at, id);

-- Links a leg to the itinerary transport item created when its option was
-- purchased onto the itinerary. Cascades from both sides.
CREATE TABLE flight_leg_itinerary_item (
    leg_id  BIGINT NOT NULL PRIMARY KEY REFERENCES flight_leg(id) ON DELETE CASCADE,
    item_id BIGINT NOT NULL REFERENCES itinerary_item(id) ON DELETE CASCADE
);

CREATE INDEX idx_flight_leg_itinerary_item_item ON flight_leg_itinerary_item(item_id);

-- Allow the new 'plane' transport mode on itinerary items.
ALTER TABLE itinerary_item DROP CONSTRAINT itinerary_item_transport_mode_check;
ALTER TABLE itinerary_item ADD CONSTRAINT itinerary_item_transport_mode_check
    CHECK (transport_mode IN ('', 'bus', 'monorail', 'skyliner', 'boat', 'walk', 'car', 'rideshare', 'minnie_van', 'plane', 'other'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM itinerary_item WHERE transport_mode = 'plane';
ALTER TABLE itinerary_item DROP CONSTRAINT itinerary_item_transport_mode_check;
ALTER TABLE itinerary_item ADD CONSTRAINT itinerary_item_transport_mode_check
    CHECK (transport_mode IN ('', 'bus', 'monorail', 'skyliner', 'boat', 'walk', 'car', 'rideshare', 'minnie_van', 'other'));

DROP TABLE flight_leg_itinerary_item;
DROP TABLE flight_price;
DROP TABLE flight_leg;
DROP TABLE flight_option;

-- +goose StatementEnd
