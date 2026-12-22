# Job service

[![CI](https://github.com/conoregann/job-service/actions/workflows/ci.yml/badge.svg)](https://github.com/conoregann/job-service/actions/workflows/ci.yml)

A background job service for apps with slow or unreliable work. It saves each job, runs it, retries failures and keeps the ones that need a person.

> **Status: milestone 3 of 8, done.** Jobs are sent to handlers, retried when they fail and recovered after a crash. Restarts don't lose jobs. It runs locally for now. The cloud comes next. See the [roadmap](docs/roadmap.md).

## How it will work

```mermaid
flowchart LR
    app[Your app] -->|submit job| service[Job service]
    service <--> db[(PostgreSQL)]
    service -->|signed request| handler[Your handler]
    handler -->|succeeded| done[Done]
    handler -->|failed| retry[Wait and retry]
    retry --> service
    retry -->|8 attempts used| dead[Kept for review]
```

Your app gets a reply as soon as the job is saved. A worker then calls your handler, and tries again if it fails. If the worker crashes, another one takes over.

## Run it

You need [Docker](https://docs.docker.com/get-docker/) and [Go 1.27](https://go.dev/dl/) or newer.

```sh
make db
make handler   # a fake handler, in its own terminal
make run       # the service, in another
```

Then open [localhost:8090/readyz](http://localhost:8090/readyz). It says `ready` when the database is connected.

Submit a job that fails once, then succeeds about 10 seconds later:

```sh
curl localhost:8090/v1/jobs \
  -H 'Authorization: Bearer local-dev-key' \
  -H 'Idempotency-Key: first-job' \
  -d '{"kind": "demo.task", "payload": {"fail_times": 1}}'
```

See what happened:

```sh
curl localhost:8090/v1/jobs -H 'Authorization: Bearer local-dev-key'
```

Run the tests with `make test`. They use the same local PostgreSQL, and create and remove their own databases.

## Main decisions

- **PostgreSQL is the queue.** Jobs and their state change together in one transaction, with one system to run. Redis would be faster, but it is another thing to operate.
- **Jobs run at least once.** After a crash, nobody can be sure whether the work finished. Trying again is safe when handlers recognise repeats.
- **Claims expire.** A crashed worker can't hold a job forever, and a late result from an old worker is rejected.

[All decisions](docs/decisions.md), with the alternatives.

## Limits

- It is planned for one small machine, so it won't be highly available.
- Handlers must cope with receiving the same job twice.
- Nothing has been measured yet. Every target in the documents is marked as one.

## Documentation

[Outline](docs/outline.md) · [Architecture](docs/architecture.md) · [Reliability](docs/reliability.md) · [API](docs/api.md) · [Roadmap](docs/roadmap.md) · [Everything else](docs/README.md)

## Licence

[MIT](LICENSE)
