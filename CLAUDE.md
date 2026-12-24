# Job service

Background jobs in Go on PostgreSQL. Read [architecture](docs/architecture.md) and [reliability](docs/reliability.md) before changing how jobs move. The [roadmap](docs/roadmap.md) says what comes next.

## Rules

- PostgreSQL is the queue. A job and its state change together, in one transaction.
- Jobs run at least once. Never promise exactly once.
- Reject a late result from a worker whose claim has expired.
- A client can never read or change another client's jobs. Visitors see samples only.
- Every promise needs a test that fails when the promise is broken. Follow [testing](docs/testing.md), and never use `sleep` to wait for a result.
- Record a choice between real options in [decisions](docs/decisions.md).

## Checks

- While working, run the tests for what you changed. Before finishing, run `make check` once, with the database from `make db`.
- After changing claims, leases or retries, also run `make test-claim`.

## Git

- Branch from `main` with `feat/`, `fix/`, `chore/`, `refactor/` or `docs/`. Commit as `type: summary`.
- Merging to `main` releases to the live server, so merging always needs a go-ahead.
