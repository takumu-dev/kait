# Kait

Kait is a webhook delivery service. Apps publish events to it through an HTTP API. Kait delivers each event to the HTTPS endpoints that their customers register, signs each request, retries failures and keeps a full log of every attempt.

The name is Indonesian for "hook".

## Requirements

- Go 1.27 or later
- Docker with Compose, for Postgres and the integration tests

## Run locally

```sh
cp .env.example .env
make up      # start Postgres on 127.0.0.1:5432 (set KAIT_PG_PORT to use another port)
make build
set -a; . ./.env; set +a
./bin/kait
```

`KAIT_DATABASE_URL` must be a full URL that names the user, host, port and database, for
example `postgres://kait:kait@127.0.0.1:5432/kait?sslmode=disable`. Write `@` in a password as
`%40`.

## Use the API

Create a tenant. The command prints its first API key once:

```sh
./bin/kait tenant create --name acme
```

Then call the API with the key:

```sh
curl -H "Authorization: Bearer $KEY" -d '{"name": "Ann", "external_id": "cust-1"}' \
  http://127.0.0.1:8080/v1/consumers
curl -H "Authorization: Bearer $KEY" http://127.0.0.1:8080/v1/consumers/cust-1
```

Give the consumer an endpoint. The response holds the endpoint's signing secret:

```sh
curl -H "Authorization: Bearer $KEY" \
  -d '{"url": "https://example.com/hooks", "event_types": ["invoice.paid"]}' \
  http://127.0.0.1:8080/v1/consumers/cust-1/endpoints
```

`api/openapi.json` describes every route, body and error.

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `KAIT_DATABASE_URL` | (required) | Postgres URL that names the user, host, port and database |
| `KAIT_HTTP_ADDR` | `:8080` | Address the HTTP server listens on |
| `KAIT_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `KAIT_SHUTDOWN_TIMEOUT` | `15s` | Time that a stop may take to finish requests and close connections |

Query parameters in `KAIT_DATABASE_URL`, such as `sslmode`, `search_path`, `role` or `options`,
apply to the database session. Kait only checks that they do not change the user, host, port or
database.

Keep `KAIT_SHUTDOWN_TIMEOUT` above 2s. `GET /readyz` waits up to 2s for Postgres, so a shorter
timeout can end a stop with an error while a readiness check is still running.

The first SIGTERM or SIGINT starts a graceful stop. A second one ends the process at once,
unless the signal was ignored when Kait started (as SIGINT is for a background job of a
non-interactive shell); then only SIGTERM can end it early.

## Test

```sh
make test    # unit and integration tests, with the race detector
make lint
```

The integration tests start their own Postgres container with testcontainers, so Docker must be running.
