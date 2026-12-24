# Job service

Background jobs that survive failures. It saves each job, runs it, retries it when it fails, and keeps the ones that need a person.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/overview-dark.png">
  <img src="docs/images/overview.png" alt="The overview page. A diagram follows jobs from submitted to waiting, running and succeeded, with the number that took each path in the last 24 hours.">
</picture>

**[See it running](https://jobs.conor.studio)** with made-up sample jobs, one a minute. [Email to Order](https://github.com/conoregann/email-to-order) is its first real user.

[![CI](https://github.com/conoregann/job-service/actions/workflows/ci.yml/badge.svg)](https://github.com/conoregann/job-service/actions/workflows/ci.yml)

## How it works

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

1. **Submit.** Your app gets a reply as soon as the job is saved.
2. **Run.** A worker calls your handler, and tries again if it fails.
3. **Recover.** If the worker crashes, another one takes over.

## Run locally

You need [Docker](https://docs.docker.com/get-docker/) and [Go 1.27](https://go.dev/dl/) or newer.

```sh
make db
make handler   # a fake handler, in its own terminal
make run       # the service, in another
```

Submit a job that fails once, then succeeds about 10 seconds later:

```sh
curl localhost:8090/v1/jobs \
  -H 'Authorization: Bearer local-dev-key' \
  -H 'Idempotency-Key: first-job' \
  -d '{"kind": "demo.task", "payload": {"fail_times": 1}}'
```

Watch it at [localhost:8090](http://localhost:8090). Log in with `local-password` to see every client's jobs.

`make test` runs the tests against the same PostgreSQL. They create and remove their own databases.

## Main decisions

- **PostgreSQL is the queue.** Jobs and their state change together in one transaction, with one system to run.
- **Jobs run at least once.** After a crash, nobody can be sure whether the work finished, so handlers must recognise repeats.
- **Claims expire.** A crashed worker can't hold a job forever, and a late result from an old worker is rejected.

It runs on one small machine, so it isn't highly available. That machine [sustains 18 short jobs a second](docs/testing.md#on-the-server-24-december-2026), started within a quarter of a second.

## Learn more

| Read | To learn |
|---|---|
| [Architecture](docs/architecture.md) | The parts, and how a job moves through them |
| [Reliability](docs/reliability.md) | What happens when something fails |
| [API](docs/api.md) | How to submit jobs and receive them |
| [Decisions](docs/decisions.md) | Why this option and not another |
| [Roadmap](docs/roadmap.md) | What is done and what is next |

[All documents](docs/README.md) · [MIT licence](LICENSE)
