# Infrastructure

Everything runs on one small Google Cloud machine. That is cheap and easy to understand, and it means a machine failure stops the service. This is a deliberate choice for a small project.

The service has run here since 22 December 2026. Merging to `main` releases it.

## What runs where

| Piece | Choice |
|---|---|
| Machine | `e2-micro` in `us-east1`, the eligible region closest to Ireland |
| System | Debian 13 with Debian's own Docker and Compose packages |
| Containers | The job service, PostgreSQL, the fake handler, Cloudflare Tunnel, the sample-job generator and Grafana Alloy |
| Disk | 30 GB standard persistent disk |
| Address | `jobs.conor.studio`. Cloudflare handles HTTPS and passes requests through the tunnel |

### Memory

The machine has 964 MB. With one sample job a minute, **577 MB** was in use on 23 December 2026, just after a release:

| Use | Memory |
|---|---:|
| Grafana Alloy | 84 MB |
| PostgreSQL | 32 MB |
| Cloudflare Tunnel | 26 MB |
| Job service | 10 MB |
| Sample-job generator | 5 MB |
| Fake handler | 3 MB |
| System and Docker | The rest |

This must be measured again under load. Each container has a memory limit, 1 GB of swap covers short peaks, and PostgreSQL accepts 15 connections. If it doesn't fit, replace Alloy first, as it is the largest optional part.

### Processor

An `e2-micro` can use two processors in bursts of about 30 seconds, but sustains only **a quarter of one**. Short tests will therefore look better than reality, so load tests must run for at least 10 minutes.

## Free limits

Checked against the providers' pages on **21 December 2026**. Check again before creating anything.

| Service | Free each month | Planned use |
|---|---|---|
| [Compute Engine](https://cloud.google.com/free/docs/free-cloud-features) | One `e2-micro` in `us-west1`, `us-central1` or `us-east1` | One |
| Disk | 30 GB standard | 30 GB |
| Outgoing traffic | 1 GB from North America | Well below 1 GB, to be measured |
| Artifact Registry | 0.5 GB | Three newest images |
| Secret Manager | 6 active versions, 10,000 reads | One, or two while changing it |
| Cloud Storage | 5 GB in the same regions | 14 backups |
| [Uptime checks](https://cloud.google.com/stackdriver/pricing) | 1,000,000 | About 130,000. Alerts on them are free too |
| [Grafana Cloud](https://grafana.com/pricing/) | 10,000 active series, kept for 14 days | A few hundred series |
| [Public IPv4 address](https://cloud.google.com/vpc/network-pricing) | **One hour only** | All month. See below |

### The public address

Google charges $0.005 an hour for a public IPv4 address in use, which is **about $3.65 a month**. The free machine allowance doesn't mention an exception. The machine needs a route to the internet to receive jobs and to call handlers.

| Option | Cost | Trade-off |
|---|---|---|
| **A. Pay for the address** | About $3.65 a month | Simple and conventional |
| **B. IPv6 only, with Cloudflare Tunnel for visitors** | Expected $0, to confirm on the first bill | Every service it calls must support IPv6. More parts to run |
| **C. No public address, with Google's NAT for outgoing traffic** | More than A | Better isolation, but no saving |

**Decision: B,** to keep the project free. Google doesn't charge for external IPv6 addresses. The machine also has a private IPv4 address, which is free and is used by Google's SSH proxy. Nothing can connect from the internet except through that proxy. On 22 December 2026 the server reached Docker Hub, Artifact Registry, Secret Manager, Cloud Storage, Debian, Cloudflare and Grafana over IPv6, and the tunnel connected. Containers also need Docker's IPv6 address translation, which Debian's version leaves off, so the startup script turns it on.

Email to Order's host, Render, had no IPv6 address when checked on 22 December 2026. The likely answer is a proxied Cloudflare address in front of it, to be tested before milestone 6.

### Avoiding other charges

- A budget alert at €1 a month, after free limits. **It warns, but doesn't stop spending.**
- Automatic deletion of old images and of backups older than 14 days.
- No load balancer, managed database, Cloud NAT or snapshots.
- Check the billing report by service after one day, one week and each month.

## Terraform

Terraform manages the machine, disk, network, firewall, identities, image store, secret containers, backup bucket, budget alert, and the dashboard and alerts in Grafana.

- State is kept in a separate, versioned storage bucket. That bucket is created once by hand, as Terraform can't store state in a bucket that doesn't exist yet. Two APIs that Terraform needs in order to read the project are also turned on by hand:

  ```bash
  gcloud storage buckets create gs://job-service-518510-terraform --project=job-service-518510 --location=us-east1 --uniform-bucket-level-access --public-access-prevention
  gcloud storage buckets update gs://job-service-518510-terraform --versioning
  gcloud services enable cloudresourcemanager.googleapis.com cloudbilling.googleapis.com --project=job-service-518510
  ```
- The Cloudflare Tunnel is also set up by hand. It has one route, from `jobs.conor.studio` to `http://job-service:8090`.
- Terraform needs a Grafana login and the address for alert emails, which aren't in the repository. The login is a service account token with the Editor role:

  ```bash
  export GRAFANA_AUTH=$(security find-generic-password -s job-service-grafana -w)
  export TF_VAR_alert_email=<address>
  ```
- CI checks formatting and validity. Changes are planned and applied by a person at first.
- The disk and backup bucket are protected from accidental deletion.
- Use one folder and no modules. There is only one environment.

## Deployment

```mermaid
flowchart LR
    merge[Merge to main] --> test[Tests]
    test --> build[Build image]
    build --> push[Artifact Registry]
    push --> swap[Replace container, which migrates the database]
    swap --> check{Ready?}
    check -->|yes| done[Done]
    check -->|no| undo[Start previous image]
```

- Images are named after the commit, so what is running is always known.
- GitHub signs in with Workload Identity Federation: short-lived access and no stored key.
- Replacing the only container causes **a short interruption, usually a few seconds**. If handlers are still running, it can take up to 45 seconds. Clients retry with the same key, so no job is lost.
- A release that isn't ready after about 30 seconds is undone by [the release script](../deploy/deploy.sh). Tested on the server on 22 December 2026 with a version that crashed on start: the previous one was back after 38 seconds, and the public address was down for about 31.
- Undoing a release restores the previous program, not the database. Migrations must therefore work with both versions.

## Backups

| | |
|---|---|
| **What** | Compressed `pg_dump`, every night at 03:15 UTC, checked by reading it back before it is uploaded |
| **Where** | Cloud Storage, in the same region |
| **Kept** | 14 days |
| **Protection** | The machine can add backups, but not read, change or remove them |
| **Target** | Lose at most 24 hours of data, and restore within 1 hour |

A backup counts only once it has been restored. In a local test on 22 December 2026, 50,000 finished jobs made a 1.8 MB backup and were restored in about a second, with the same contents. The same day, a restore on the server took 29 seconds with only a handful of jobs. Most of that was probably spent letting a 40-second job finish. That job was running when the backup was made, so it ran again afterwards, as expected.

On 23 December 2026 a new, empty machine was created, given the service and restored from a backup in **5 minutes 44 seconds**, against a target of 1 hour. Its finished jobs matched the live ones. There were only seven, so the time is almost all setup:

| Step | Finished after |
|---|---:|
| Machine created | 11 s |
| Docker installed | 2 min 23 s |
| Service released | 5 min 27 s |
| Backup restored and service ready | 5 min 44 s |

The test left out the tunnel and metrics, so that the copy got no real traffic. It also doesn't include noticing the failure or starting the work.

**After a restore,** some jobs that had already finished will appear unfinished and run again. Handlers will recognise them by job ID.

## Environments

| | Local | CI | Production |
|---|---|---|---|
| Database | Docker Compose | Service container | Docker Compose |
| Handlers | Fake | Fake | Fake and Email to Order |
| Secrets | `.env` placeholders | Test values | Secret Manager |

There is no staging environment. It would need a second machine, which isn't free. Tests, a readiness check and quick rollback cover part of that gap.
