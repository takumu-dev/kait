# Changelog

Every notable change to Kait is written here. The format follows
[Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning 2.0.0](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `kait tenant create --name <name>`: creates a tenant and prints its first API key once. Kait
  stores only the key's prefix and a SHA-256 hash.
- API keys: every `/v1` request needs `Authorization: Bearer <key>`; a tenant only ever sees its
  own data.
- Consumers: create, list, read, update and delete under `/v1/consumers`. A path names a consumer
  by its `con_` ID or by the tenant's own `external_id`.
- Endpoints: create, list, read, update and delete under `/v1/consumers/{consumer}/endpoints`.
  Each endpoint has a `whsec_` signing secret (returned on create and by `GET …/secret`), an
  event type filter (an empty list matches every event type) and a state, `active` or
  `disabled`. Deleting a consumer deletes its endpoints. Endpoint URLs are plain ASCII, at
  most 2048 characters, with a port from 1 to 65535.
- Changes to the same consumer or endpoint at the same time are all kept: an update locks the
  row while it merges the change.
- Prefixed IDs (`con_…`, `ten_…`) in lowercase Crockford base32, sortable by creation time.
- Errors as RFC 9457 problem details with stable `urn:kait:problem:<name>` types; lists with
  `limit` and `after` paging; `/v1` answers 503 until start-up migrations finish.
- `api/openapi.json`, an OpenAPI 3.1 description of the API.
- `kait` binary that reads its configuration from `KAIT_*` environment variables, logs JSON to
  stderr, applies the embedded SQL migrations at start-up and serves HTTP until SIGTERM or SIGINT.
- `GET /healthz` (the process runs) and `GET /readyz` (Postgres answers and no migration is
  pending). Both answer from the moment the port opens, also while migrations run. `/readyz`
  only reads from the database.
- Every log line is JSON, including configuration and start-up errors. Start-up logs `migrated`
  with the schema version.
- A second SIGTERM or SIGINT ends the process at once, without waiting for the graceful stop.
- Graceful shutdown: the server stops taking connections and finishes requests in progress within
  `KAIT_SHUTDOWN_TIMEOUT` (default 15s).
- Migrations hold a Postgres advisory lock, so instances that start together apply each migration
  once.
- Configuration errors name each bad variable and never show the database password.
  `KAIT_DATABASE_URL` must be a full `postgres://` or `postgresql://` URL that names the user,
  host, port and database, so the `PG*` variables can never choose the server or the database.
  Kait also checks that the driver reads the same user, host, port and database as the URL shows,
  so a host list or a query parameter such as `dbname=` cannot change them. A bad or taken listen address fails before the database
  changes.
- A stop signal during start-up (for example while another instance holds the migration lock)
  ends the process cleanly, with exit code 0.
- The first migration, which creates the `tenants` table.
- Docker Compose file with Postgres 19 for local development.
- CircleCI pipeline that checks commit messages, runs golangci-lint, and runs the tests with
  the race detector against a real Postgres.
