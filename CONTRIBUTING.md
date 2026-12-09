# Contributing

## Layout

Packages follow the domain, not technical layers:

- `internal/tenancy`, `internal/endpoint` and `internal/delivery` hold the domain. Each keeps its
  rules in plain Go types (a state change is a method that needs no database) and its SQL next to
  them, behind a small package interface.
- `internal/signing` signs and verifies requests per the Standard Webhooks spec.
- `internal/httpapi` and `internal/web` are thin: they decode a request, call a domain package and
  encode the answer.
- `internal/platform` holds shared infrastructure: configuration, migrations and test helpers.
- `cmd/kait` wires the process together.

Domain packages never import `httpapi`, `web` or `cmd`, and `platform` imports no domain package.
Add an interface only where two implementations exist; the clock and the outbound HTTP client are
injected.

## Branches

Kait uses [git flow](https://nvie.com/posts/a-successful-git-branching-model/):

- `main` holds released versions only. Each merge into it is tagged with its version, for
  example `0.1.0`.
- `develop` is the integration branch and the base for new work.
- `feature/<name>` branches from `develop` and merges back into it.
- `release/<version>` branches from `develop`, then merges into `main` and back into `develop`.
- `hotfix/<version>` branches from `main`, then merges into `main` and back into `develop`.

Merges into `develop` and `main` use `--no-ff`. Nothing is committed straight to either branch.

## Commit messages

Commit subjects follow [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/):
`type(scope)!: description`, where the type is one of `build`, `chore`, `ci`, `docs`, `feat`,
`fix`, `perf`, `refactor`, `revert`, `style` or `test`. The scope and `!` (a breaking change) are
optional. CI checks every subject with `scripts/check-commits.sh`, which you can run yourself:

```sh
scripts/check-commits.sh develop..HEAD
```

## Changelog

Each change that a user of Kait can see (a `feat`, a `fix`, a breaking change) adds a line under
`## [Unreleased]` in `CHANGELOG.md`, in the same branch. A release moves those lines under a new
version heading with the release date.

## Checks

Before you push, run:

```sh
make lint
make test
```

The tests start Postgres in Docker, so Docker must be running.
