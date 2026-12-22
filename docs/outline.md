# Outline

A Go service that accepts background jobs, runs them, retries failures and sets aside the ones that keep failing. [Email to Order](https://github.com/conoregann/email-to-order) is its first user.

## Setup

| Part | Choice |
|---|---|
| **App** | One Go program containing the API, workers and admin page |
| **Database** | PostgreSQL on the same machine, also used as the queue |
| **Machine** | Google Cloud `e2-micro` in an eligible US region, running Docker Compose |
| **Infrastructure** | Terraform |
| **Deployment** | GitHub Actions, signing in to Google Cloud without stored keys |
| **Images, secrets and backups** | Artifact Registry, Secret Manager and Cloud Storage, within their free limits |
| **Monitoring** | Grafana Cloud free plan and an external uptime check |
| **Document extraction** | Gemini free tier, called by Email to Order, with made-up orders only |

## Core behaviour

- One worker at a time holds the claim on a job.
- Claims expire, so another worker can recover a job after a crash.
- Failed jobs retry with increasing delays, then become `dead`.
- A job may run more than once, so handlers must ignore repeats.
- Workers call only preconfigured addresses, using signed requests.

## Admin page

- **Public, read-only:** job counts, a filtered list, and each job's attempts and errors. Sample data only.
- **After login:** retry a dead job.
- **Built with:** Go HTML templates, with no separate front-end app.

## Milestones

| # | Build | Move on when |
|---|---|---|
| 0 | Foundation: docs, server, database connection, migrations, CI | Tests pass in CI against real PostgreSQL |
| 1 | Submit, claim and complete a job | 20 workers claim 1,000 jobs exactly once each |
| 2 | Expiring claims, retries and dead jobs | A killed worker's job is recovered, and its late result is rejected |
| 3 | Clean shutdown | A restart under load loses no jobs |
| 4 | Google Cloud, Terraform, deployment, backups and alerts | A merge deploys itself, a test alert arrives and a backup has been restored |
| 5 | Admin page | A visitor can view sample jobs, but only the operator can retry one |
| 6 | Email to Order integration | A repeated job creates only one extraction, even after a slow start |
| 7 | Load test and planned failures | Results are recorded for a stopped worker, a stopped database and an always-failing job |
| 8 | README results and incident report | It has run for 30 days, with 99% of due jobs starting within five seconds |

The [roadmap](roadmap.md) breaks these into tasks.

## Leave out

Kubernetes, Redis, managed databases, scheduled jobs, workflow builders and multiple user accounts.

## Keep it free

- Set a €1 budget alert before creating anything. It warns but doesn't stop charges.
- Use only the free machine type, region and disk.
- Settle how to handle the public IP address, which **isn't free**. See [infrastructure](infrastructure.md#the-public-address).
- Delete old images and backups automatically.
- Use a fake handler for load tests.
