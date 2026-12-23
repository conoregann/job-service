# Data model

Two tables hold everything: `jobs` for the current state and `job_attempts` for history. The database enforces the important rules, so a mistake in the program can't easily break them.

## `jobs`

| Column | Type | Meaning | Added in |
|---|---|---|---|
| `id` | `uuid` | Time-ordered ID, created by PostgreSQL 18 (`uuidv7`) | 1 |
| `client` | `text` | Who submitted it, taken from the API key | 1 |
| `kind` | `text` | What sort of job it is. Decides which handler is called | 1 |
| `payload` | `jsonb` | Input for the handler. A JSON object | 1 |
| `idempotency_key` | `text` | The client's own name for this request | 1 |
| `status` | `text` | `queued`, `running`, `succeeded` or `dead` | 1 |
| `run_at` | `timestamptz` | When it is next due | 1 |
| `created_at` | `timestamptz` | When it was accepted | 1 |
| `finished_at` | `timestamptz` | When it succeeded or died | 1 |
| `attempts` | `integer` | How many times it has been claimed | 2 |
| `max_attempts` | `integer` | When to give up. An operator retry raises it | 2 |
| `lease_token` | `uuid` | Proof of the current claim | 2 |
| `lease_expires_at` | `timestamptz` | When the claim can be taken over | 2 |
| `last_error` | `text` | Short reason for the latest failure | 2 |

## `job_attempts`

Added in milestone 2. One row for each claim, identified by `(job_id, number)`.

| Column | Meaning |
|---|---|
| `job_id`, `number` | Which job, and which try |
| `due_at` | When this attempt should have started |
| `started_at`, `finished_at` | When it ran |
| `outcome` | `succeeded`, `failed`, `expired` or `released`. Empty while running |
| `http_status` | What the handler returned, if it answered |
| `error` | Short, cleaned-up reason |

`started_at - due_at` is the start delay, so the 5-second target can be checked from the database without relying on a monitoring provider's history.

## Rules in the database

| Rule | Enforced by |
|---|---|
| The same client can't create two jobs with one key | Unique index on `(client, idempotency_key)` |
| Status is one of four values | Check constraint |
| Payload is an object | Check constraint |
| Finished jobs, and only finished jobs, have `finished_at` | Check constraint |
| Running jobs, and only running jobs, have a claim | Check constraint, milestone 2 |
| Attempts can't exceed the maximum | Check constraint, milestone 2 |

## Indexes

| Index | Used for |
|---|---|
| `jobs (run_at, id)` where `queued` | Finding the next due job |
| `jobs (client)` where `queued` or `running` | Counting a client's unfinished jobs |
| `jobs (lease_expires_at)` where `running` | Finding expired claims. Milestone 2 |
| `jobs (id)` where `dead` | Finding dead jobs, newest first. The other lists are fast without an index of their own |

Partial indexes stay small because finished jobs leave them. Check each one with `EXPLAIN (ANALYZE, BUFFERS)` on 100,000 rows before relying on it.

## Queries that need care

**Claim a job.** In one transaction: pick the job that has been due longest, skip rows another worker has locked (`FOR UPDATE SKIP LOCKED`), then mark it running with a new token and expiry. Return the whole job, so no second read is needed.

**Record a result.** Update only where the ID, `running` status and token all match. If no row changes, the claim was lost: log it and discard the result.

**Submit a job.** Insert, and do nothing on a key conflict. If nothing was inserted, read the existing job. The same kind and payload means a repeat, so return it. Anything different is a conflict. `jsonb` comparison ignores key order and spacing.

**Recover expired claims.** Process a limited number each time, also with `SKIP LOCKED`. Jobs with no attempts left become `dead`.

## Keeping and deleting

| Data | Keep for | Reason |
|---|---|---|
| Succeeded jobs and attempts | 45 days | Covers the 30-day measurement with some margin |
| Dead jobs | Until retried or removed by the operator | They need a decision |
| Load-test jobs | Delete after recording results | They would distort the real figures |

A key can be reused once its job has been deleted, so clients must not rely on it for longer than 45 days.

## Changing the schema

- Migrations are numbered SQL files, applied in order and recorded in `schema_migrations`.
- A database lock stops two copies of the program migrating together.
- Never edit a migration that has been deployed. Add another.
- **Add first, remove later.** The previous version of the program must still work after a migration, so a deployment can be undone without restoring a backup.
