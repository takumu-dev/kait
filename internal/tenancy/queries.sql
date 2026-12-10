-- name: CreateTenant :one
INSERT INTO tenants (name) VALUES ($1) RETURNING id;

-- name: CreateAPIKey :exec
INSERT INTO api_keys (tenant_id, prefix, hash) VALUES ($1, $2, $3);

-- name: APIKeyByPrefix :one
SELECT id, tenant_id, hash FROM api_keys WHERE prefix = $1;

-- name: TouchAPIKey :exec
UPDATE api_keys SET last_used_at = now() WHERE id = $1;
