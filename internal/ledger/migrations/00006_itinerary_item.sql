-- +goose Up
-- +goose StatementBegin

-- ItineraryItem is one planned thing on one day of a trip: a park day, a
-- dining reservation, a self-catered meal, a Lightning Lane selection,
-- transport, or a note. Design: ONE wide table with a kind discriminator
-- rather than a table per kind — the kinds share day/time/title/notes and
-- are always listed together, chronologically. Which columns apply to which
-- kind (and which are required) is enforced in internal/itinerary
-- (Item.Normalized / Item.Validate), not here; the CHECKs below only pin
-- each enum column to its legal values and keep times coherent.
--
-- Table name is singular, per the convention 00003 established.
CREATE TABLE itinerary_item (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    trip_id        BIGINT      NOT NULL REFERENCES trip(id) ON DELETE CASCADE,
    day            DATE        NOT NULL,
    kind           TEXT        NOT NULL,
    start_time     TIME,                       -- NULL = untimed
    end_time       TIME,                       -- only with start_time
    title          TEXT        NOT NULL DEFAULT '',
    park           TEXT        NOT NULL DEFAULT '', -- park code, see internal/itinerary
    meal_slot      TEXT        NOT NULL DEFAULT '',
    meal_source    TEXT        NOT NULL DEFAULT '',
    ll_pass        TEXT        NOT NULL DEFAULT '',
    booked         BOOLEAN     NOT NULL DEFAULT false,
    confirmation   TEXT        NOT NULL DEFAULT '',
    party_size     INTEGER     NOT NULL DEFAULT 0 CHECK (party_size >= 0), -- 0 = unset
    transport_mode TEXT        NOT NULL DEFAULT '',
    origin         TEXT        NOT NULL DEFAULT '',
    destination    TEXT        NOT NULL DEFAULT '',
    notes          TEXT        NOT NULL DEFAULT '',
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (kind IN ('park', 'dining', 'meal', 'lightning_lane', 'transport', 'note')),
    CHECK (end_time IS NULL OR (start_time IS NOT NULL AND start_time < end_time)),
    CHECK (meal_slot IN ('', 'breakfast', 'lunch', 'dinner', 'snack')),
    CHECK (meal_source IN ('', 'room', 'packed')),
    CHECK (ll_pass IN ('', 'multi', 'single')),
    CHECK (transport_mode IN ('', 'bus', 'monorail', 'skyliner', 'boat', 'walk', 'car', 'rideshare', 'minnie_van', 'other'))
);

CREATE INDEX idx_itinerary_item_trip_day ON itinerary_item(trip_id, day, id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE itinerary_item;

-- +goose StatementEnd
