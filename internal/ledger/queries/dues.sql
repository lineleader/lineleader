-- name: ListDuesRates :many
SELECT use_year, rate_micros
FROM dues_rate
ORDER BY use_year;

-- name: UpsertDuesRate :exec
INSERT INTO dues_rate (use_year, rate_micros) VALUES ($1, $2)
ON CONFLICT (use_year) DO UPDATE SET rate_micros = EXCLUDED.rate_micros;

-- name: DeleteDuesRate :exec
DELETE FROM dues_rate WHERE use_year = $1;

-- name: ListPublishedDuesRates :many
SELECT resort_code, subsidized, use_year, rate_micros, source
FROM published_dues_rate
ORDER BY resort_code, subsidized, use_year;

-- name: UpsertPublishedDuesRate :exec
INSERT INTO published_dues_rate (resort_code, subsidized, use_year, rate_micros, source)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (resort_code, subsidized, use_year)
DO UPDATE SET rate_micros = EXCLUDED.rate_micros, source = EXCLUDED.source;

-- name: DeletePublishedDuesRate :exec
DELETE FROM published_dues_rate
WHERE resort_code = $1 AND subsidized = $2 AND use_year = $3;
