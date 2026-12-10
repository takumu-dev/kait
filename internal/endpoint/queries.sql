-- name: ListConsumers :many
SELECT id, external_id, name, created_at FROM consumers
WHERE tenant_id = sqlc.arg(tenant_id) AND (sqlc.narg(after)::uuid IS NULL OR id < sqlc.narg(after))
ORDER BY id DESC
LIMIT sqlc.arg(row_limit);
