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

-- name: DeleteConsumer :execrows
DELETE FROM consumers WHERE tenant_id = $1 AND id = $2;
