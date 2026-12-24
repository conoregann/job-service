# Architecture

One Go program does three jobs: it serves the API, runs the workers and shows the admin page. PostgreSQL stores everything. There is no separate queue.

```mermaid
flowchart LR
    client[Client app] -->|submit job| api
    visitor[Visitor or operator] --> admin
    subgraph vm[One Google Cloud machine]
        tunnel[Cloudflare Tunnel]
        subgraph app[Go program]
            api[API]
            admin[Admin page]
            workers[Workers]
            recovery[Recovery loop]
        end
        db[(PostgreSQL)]
        api --> db
        admin --> db
        workers <--> db
        recovery --> db
    end
    workers -->|signed request| handler[Handler in client app]
    app -.metrics.-> grafana[Grafana Cloud]
    db -.nightly backup.-> storage[Cloud Storage]
```

Requests from the internet reach the API and admin page through Cloudflare, which handles HTTPS, and then the tunnel. It is drawn separately to keep the diagram readable.

## Parts

| Part | Responsible for | Not responsible for |
|---|---|---|
| **API** | Checking the caller and the request, saving the job | Running any work |
| **Workers** | Claiming a due job, calling its handler, recording the result | Knowing what the job means |
| **Recovery loop** | Finding expired claims and returning those jobs to the queue | Stopping the old worker |
| **Admin page** | Showing jobs, and retrying dead ones | Editing payloads |
| **PostgreSQL** | Deciding who holds a job, and what time it is | Business rules about retries |
| **Handler** | Doing the work once, even if asked twice | Retrying |

## Life of a job

```mermaid
stateDiagram-v2
    [*] --> queued: submitted
    queued --> running: claimed when due
    running --> succeeded: handler says yes
    running --> queued: temporary failure, or claim expired
    running --> dead: permanent failure, or no attempts left
    dead --> queued: operator retries
    succeeded --> [*]
```

A job waiting for its next attempt is `queued` with a later due time. It doesn't need a state of its own.

## One successful job

```mermaid
sequenceDiagram
    participant C as Client
    participant A as API
    participant D as PostgreSQL
    participant W as Worker
    participant H as Handler
    C->>A: POST /v1/jobs
    A->>D: save job
    A-->>C: 201, job ID
    W->>D: claim one due job
    D-->>W: job and claim token
    Note over W,D: transaction ends here
    W->>H: signed request
    H-->>W: 200
    W->>D: mark succeeded, if the token still matches
```

**No transaction stays open while a handler runs.** A slow handler would otherwise hold a database connection and stop PostgreSQL cleaning up old rows.

## Rules the code must keep

1. A job is saved before the client is told it was accepted.
2. Only the current claim token can change a running job.
3. Every state change is one database transaction.
4. PostgreSQL's clock decides when a job is due and when a claim expires. The program's clock is never used for either.
5. Workers never call an address that came from a request.
6. Every loop and network call has a limit.

## Code layout

```text
cmd/job-service/       starts the program
cmd/fake-handler/      a handler that fails on request
cmd/sample-jobs/       submits one made-up job a minute
deploy/                what runs on the server, and how to release it
infra/                 Google Cloud setup, in Terraform
internal/adminpage/    the pages for visitors and the operator
internal/fakehandler/  the same handler, for tests
internal/handler/      signs and sends jobs, and reads the replies
internal/httpapi/      API and health checks
internal/job/          the job itself, and shared errors
internal/postgres/     connection, migrations and queries
internal/postgrestest/ a separate database for each test
internal/worker/       claims jobs, retries them and recovers lost ones
```

Everything is under `internal/` because this is a service and not a library.

## Limits, and what breaks first

| Load | Likely first problem | Next step |
|---|---|---|
| Today's target | None expected | – |
| 10 times | All workers busy waiting for slow handlers | Raise the worker count, as waiting uses little processor time |
| 100 times | Shared processor and disk writes on the small machine | Larger machine, then move PostgreSQL off it |
| Beyond that | Contention and table clean-up in one busy queue table | Claim in batches, split the table, or adopt a dedicated queue |

These were predictions. [Tests on the server](testing.md#on-the-server-24-december-2026) found that the processor comes first for short jobs: the free machine may use only a quarter of one processor for long. Busy workers come first for slow jobs, which is why there are now 50 workers.

Workers take turns to look for a job, so idle ones cost nothing.
