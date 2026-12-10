-- name: ListConsumers :many
SELECT id, external_id, name, created_at FROM consumers
WHERE tenant_id = sqlc.arg(tenant_id) AND (sqlc.narg(after)::uuid IS NULL OR id < sqlc.narg(after))
ORDER BY id DESC
LIMIT sqlc.arg(row_limit);

-- name: CreateConsumer :one
INSERT INTO consumers (tenant_id, external_id, name) VALUES ($1, $2, $3)
RETURNING id, external_id, name, created_at;

-- name: ConsumerByID :one
SELECT id, external_id, name, created_at FROM consumers WHERE tenant_id = $1 AND id = $2;

-- name: ConsumerByExternalID :one
SELECT id, external_id, name, created_at FROM consumers WHERE tenant_id = $1 AND external_id = $2;

-- name: UpdateConsumer :one
UPDATE consumers SET external_id = $3, name = $4 WHERE tenant_id = $1 AND id = $2
RETURNING id, external_id, name, created_at;

-- name: DeleteConsumer :exec
DELETE FROM consumers WHERE tenant_id = $1 AND id = $2;

-- name: CreateEndpoint :one
INSERT INTO endpoints (consumer_id, url, description, event_types, secret) VALUES ($1, $2, $3, $4, $5)
RETURNING id, consumer_id, url, description, event_types, state, secret, created_at, updated_at;

-- name: ListEndpoints :many
SELECT * FROM endpoints
WHERE consumer_id = sqlc.arg(consumer_id) AND (sqlc.narg(after)::uuid IS NULL OR id < sqlc.narg(after))
ORDER BY id DESC
LIMIT sqlc.arg(row_limit);

-- name: EndpointByID :one
SELECT * FROM endpoints WHERE consumer_id = $1 AND id = $2;

-- name: UpdateEndpoint :one
UPDATE endpoints SET url = $3, description = $4, event_types = $5, state = $6, updated_at = clock_timestamp()
WHERE consumer_id = $1 AND id = $2
RETURNING *;

-- name: DeleteEndpoint :exec
DELETE FROM endpoints WHERE consumer_id = $1 AND id = $2;

-- name: LockConsumer :one
SELECT id, external_id, name, created_at FROM consumers WHERE tenant_id = $1 AND id = $2 FOR UPDATE;

-- name: LockEndpoint :one
SELECT * FROM endpoints WHERE consumer_id = $1 AND id = $2 FOR UPDATE;
