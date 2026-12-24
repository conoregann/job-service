# API

There are two contracts: how **clients** submit jobs, and how **handlers** receive them. For local use, the only kind of job is `demo.task`, which goes to a [fake handler](testing.md#fake-handler).

## For clients

Keys are set in `API_KEYS` as `client:hash` pairs separated by commas, where the hash is the SHA-256 of the key in hex. A client can have two keys while one is being replaced.

Send `Authorization: Bearer <key>` with every request. Each key belongs to one client, and a client can see only its own jobs.

| Request | Purpose | Milestone |
|---|---|---|
| `POST /v1/jobs` | Submit a job | 1 |
| `GET /v1/jobs/{id}` | Read a job | 1 |
| `GET /v1/jobs?status=dead` | List the newest 100 jobs. Leave out `status` to see all of them | 2 |
| `POST /v1/jobs/{id}/requeue` | Return a dead job to the queue with 8 more attempts. Any other job gets `409` | 2 |

### Submit

```http
POST /v1/jobs
Authorization: Bearer <key>
Idempotency-Key: extract:6f1c:1
Content-Type: application/json

{"kind": "order.extract", "payload": {"draft_id": "6f1c", "request_id": "1"}}
```

| Response | Meaning |
|---|---|
| `201 Created` | Saved. The body is the job |
| `200 OK` | Already submitted with this key. The body is the original job in its current state |
| `400` | Not valid JSON, an unknown kind, or a missing or overlong key. Keys can be up to 200 characters |
| `401` | Missing or wrong API key |
| `409` | This key was used for a different job |
| `413` | Body larger than 64 KB |
| `429` | The client has about 10,000 unfinished jobs. Wait and try again. Repeats of saved jobs still get `200` |
| `503` | The database is unavailable. **Nothing was saved, or the reply was lost.** Send the same request again |
| `503`, code `overloaded` | More than 20 requests are in progress. Wait for `Retry-After` seconds, then send the same request again |

If a client gets no reply, it should repeat the request with the **same key**. That is the reason for having one. It should wait longer after each failure, with some randomness, so that many clients don't return together.

### Job

```json
{
  "id": "0198c1de-7b1a-7c3e-9a53-0e6f3a1f2b10",
  "kind": "order.extract",
  "status": "queued",
  "attempts": 1,
  "max_attempts": 8,
  "run_at": "2027-01-10T09:30:20Z",
  "created_at": "2027-01-10T09:30:00Z",
  "finished_at": null,
  "last_error": "handler returned 503"
}
```

A list has the form `{"jobs": [...]}`.

The payload isn't returned, because clients already have it and it may be sensitive.

### Errors

```json
{"error": {"code": "key_conflict", "message": "This idempotency key was used for a different job."}}
```

Programs should check `code`. The message is for people and may change.

## For handlers

Each kind of job has an address and a signing secret in `HANDLERS`. A request can never supply an address.

```json
{"order.extract": {"url": "https://example.com/internal/jobs", "secret": "<long random text>"}}
```

```http
POST /internal/jobs
Job-Id: 0198c1de-7b1a-7c3e-9a53-0e6f3a1f2b10
Job-Attempt: 2
Job-Timestamp: 1799573420
Job-Signature: v1=<hex>
Content-Type: application/json

{"kind": "order.extract", "payload": {"draft_id": "6f1c", "request_id": "1"}}
```

### Check the signature

1. Reject the request if the timestamp is more than five minutes from now.
2. Compute HMAC-SHA256 over `timestamp.job_id.attempt.body`, using the exact bytes of the body.
3. Compare it with the header using a constant-time function.
4. Only then parse the body.

### Reply

| Handler returns | The service does |
|---|---|
| `2xx` | Marks the job succeeded |
| `409` | Retries later. Use this when an earlier attempt is still running |
| `408`, `425`, `429` or `5xx` | Retries later, or after `Retry-After` if that is longer, up to one hour |
| Nothing, or a broken connection | Retries later |
| Any other `4xx` | Marks the job dead at once. Trying again wouldn't help |
| `3xx` | Marks the job dead. Redirects are never followed |

### Rules for handlers

- **The same job can arrive more than once, even at the same time.** Record the job ID with the work, and return `200` if it is already done.
- Finish within 120 seconds. The service stops waiting after that, but can't stop the work. If the service is restarting, it waits only 30 seconds, then tries the job again later.
- Return short error codes. Up to 500 characters are stored and shown to the operator.

## Health

| Request | Meaning |
|---|---|
| `GET /healthz` | The program is running |
| `GET /readyz` | It can also reach the database |

Metrics use a separate port that isn't open to the internet.

## Changing the API

Adding a field isn't a breaking change, so clients must ignore fields they don't know. Anything that breaks an existing client goes under `/v2`.
