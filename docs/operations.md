# Operations

How to tell whether the service is healthy, and what to do when it isn't.

## Measurements

| Metric | Type | Answers |
|---|---|---|
| `jobs_submitted_total{kind}` | Counter | Is work arriving? |
| `job_attempts_total{kind,outcome}` | Counter | Are attempts working? |
| `jobs_finished_total{kind,status}` | Counter | How do jobs end? |
| `job_start_delay_seconds` | Histogram | Do jobs start on time? |
| `job_handler_duration_seconds{kind}` | Histogram | Are handlers slow? |
| `jobs_overdue_oldest_seconds` | Gauge | Is the queue stuck now? |
| `jobs_current{status}` | Gauge | How much is waiting, running or dead? |
| `workers_busy`, `workers_total` | Gauge | Do we need more workers? |
| `http_request_duration_seconds{route,code}` | Histogram | Is the API healthy? |
| `backup_last_success_timestamp_seconds` | Gauge | Is the backup recent? |

The service answers on `METRICS_ADDR`, a port of its own that isn't open to the internet. Locally that is <http://localhost:8092/metrics>. On the server, [Grafana Alloy](../deploy/config.alloy) sends these to Grafana Cloud every minute, with the machine's memory, processor, disk and last backup time. A local test sent 217 series.

If the database is down, `jobs_current` and `jobs_overdue_oldest_seconds` are missing and not zero.

**Never use a job ID, client-supplied text or an error message as a label.** Each new value creates another series, and the free plan has a limit.

Grafana's free plan keeps metrics for 14 days, which is shorter than the 30-day target period. The target is therefore calculated from `job_attempts` in the database.

## Logs

JSON to standard output, limited in size by Docker. Each line about a job includes `job_id`, `attempt` and `kind`, so its story can be followed. Payloads and secrets are never logged.

## Alerts

An alert should mean "a person needs to do something". Everything else belongs on a dashboard.

| Alert | When | First thing to check |
|---|---|---|
| **Service unreachable** | External check fails for 5 minutes | Is the machine running? |
| **No metrics** | None for 10 minutes | Is the machine or only Alloy down? |
| **Queue stuck** | Oldest overdue job is over 60 seconds for 5 minutes | Are workers busy, or stopped? |
| **Many failures** | Over 50% of attempts fail for 15 minutes, with at least 10 attempts | Which kind, and what error? |
| **New dead job** | Any dead job | Its attempts and last error |
| **Backup late** | None for 26 hours | Backup log and storage access |
| **Disk filling** | Over 80% used | Database size, logs and images |

All but the first are in [`grafana.tf`](../infra/grafana.tf). The first is a Google Cloud uptime check in [`uptime.tf`](../infra/uptime.tf), which asks for `/readyz` from three places every minute. Their rules were checked with made-up data on 23 December 2026. **New dead job** was also caused on purpose that day: it fired 72 seconds after the job died, and Grafana sent the email 30 seconds later. **Service unreachable** was caused on 24 December 2026 by taking the address offline. It opened after 7 minutes 28 seconds and closed when the address returned. The others haven't been caused on purpose yet.

An unresolved alert is repeated once a day. Grafana only sends emails to members of its organisation.

Test each alert once by causing the problem.

## Dashboard

One screen, top to bottom: **is it healthy** (start delay, oldest overdue job, dead jobs), **what is happening** (submitted, finished, attempts by result) and **why** (handler time, busy workers, memory, processor and disk).

## Runbooks

### The queue is stuck

1. Look at busy workers. If all are busy, look at handler times: a slow handler is holding them.
2. If none are busy, check the service log for database errors.
3. If neither explains it, save the logs, then restart the service. A clean stop returns running jobs.

### Many jobs are failing

1. Group recent failures by kind and error.
2. If one handler is failing, check that system first. Jobs will keep retrying for 10 to 20 minutes.
3. Fix the cause, **then** retry the dead jobs. Retrying first only uses more attempts.

### The database is down

1. Check whether the disk is full, or the container ran out of memory.
2. Free space by removing old images or logs. **Never delete PostgreSQL's own files.**
3. Start it again. Workers reconnect without help.
4. If the data is damaged, stop the service, keep a copy of the disk, then restore the latest backup.

### Restoring a backup

Run this on your own computer, because the machine isn't allowed to read backups. The current database is kept under another name.

```bash
gcloud storage ls gs://job-service-518510-backups
gcloud storage cat gs://job-service-518510-backups/<name> |
  gcloud compute ssh job-service --zone us-east1-b --tunnel-through-iap \
    --command 'sudo /opt/job-service/current/restore.sh'
```

Check the restored jobs, then remove the old copy with `dropdb`. To make a backup now, run `sudo systemctl start job-service-backup` on the machine.

### The machine is gone

1. Create it again with Terraform.
2. Run the last deployment on GitHub again. The tunnel connects by itself, so the address doesn't change.
3. [Restore the latest backup](#restoring-a-backup), then run the checks after a release.
4. Record how long it took, and which jobs were lost.

### A release went wrong

1. If the new version never became ready, the release script has already gone back. Its log is in the failed GitHub run.
2. If it is ready but misbehaves, start an older version on the machine. The registry keeps the newest three.

   ```bash
   ls /opt/job-service/releases
   sudo /opt/job-service/releases/<commit>/deploy.sh
   ```
3. Check readiness, then submit a test job.
4. Fix the problem through a normal change. Don't edit the machine by hand.

## After every release

- [ ] `/readyz` answers from outside
- [ ] A sample job succeeds
- [ ] The oldest overdue job is under five seconds
- [ ] No new kinds of error in the log

## Incident report

Write one for any failure that breaks a promise in [reliability](reliability.md), and for at least one planned failure in milestone 7.

```markdown
# <What went wrong>, <date>

**Impact:** who or what was affected, and for how long
**Noticed by:** an alert, or a person, and how long that took

## Timeline
Times in UTC.

## Cause
What happened, and why the design allowed it.

## What went well, and what didn't

## Changes
What was changed, and how we know it works.
```
