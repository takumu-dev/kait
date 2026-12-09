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

## Test

```sh
make test    # unit and integration tests, with the race detector
make lint
```

The integration tests start their own Postgres container with testcontainers, so Docker must be running.
