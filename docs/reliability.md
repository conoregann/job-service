# Reliability

## The promise

> Once a job is accepted, it is attempted **at least once**, and it ends as either `succeeded` or `dead`. It never disappears silently.

This holds while the database survives. If the machine is destroyed, jobs accepted since the last backup are lost. That can be up to 24 hours of work.

**It doesn't promise that a job runs only once.** Suppose a handler finishes, but the worker crashes before saving that. The service can't tell this apart from a crash before the work started, so it must try again.

## Claims that expire

A claim, or *lease*, is temporary ownership of a job.

| Setting | Starting value | Reason |
|---|---|---|
| Handler time limit | 120 seconds | Email to Order's free host can take over a minute to wake |
| Lease length | Time limit + 30 seconds | A healthy worker always finishes or gives up first |
| Recovery check | Every 5 seconds | Keeps recovered jobs close to the start target |

The lease isn't renewed while the handler runs. A fixed length is simpler, and it works because every handler has a time limit. The cost is slower recovery: a job can wait **up to 150 seconds** after a crash.

**Late results.** Every claim has a new random token. If worker A stalls and worker B takes over, A's token no longer matches and its result is discarded. This protects the *record* of the job. Only the handler can protect the *work* from being done twice.

## Retries

The wait doubles each time, up to 10 minutes. Half of it is random, so jobs that failed together don't all return together.

```text
base  = min(10 seconds × 2^(attempt − 1), 10 minutes)
delay = base ÷ 2 + random(0 to base ÷ 2)
```

| After attempt | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 |
|---|---|---|---|---|---|---|---|---|
| Longest wait | 10 s | 20 s | 40 s | 80 s | 160 s | 320 s | 600 s | dead |

Eight attempts cover an outage of roughly 10 to 20 minutes. Longer outages leave dead jobs that the operator can retry.

If the handler sends `Retry-After`, the longer of the two waits is used.

A released attempt counts towards the eight, because the handler may have done the work.

An expired claim also uses up an attempt, and its job is due again at once. Otherwise, a job that crashes its worker would be retried forever.

## Stopping cleanly

1. Stop claiming jobs. A claim already sent to the database is still used, because it may have been saved.
2. At the same time, stop accepting connections, and give requests in progress up to 10 seconds. Health checks fail from here on.
3. Give running handlers up to 30 seconds.
4. Return any that are left to the queue with a normal retry delay, marking the attempt `released`.
5. Close the database connection and exit.

Saving results can take up to 10 seconds more, so stopping takes at most about 40 seconds. Docker must wait longer than this before forcing a stop, so its limit is 45 seconds. If it is forced anyway, the leases expire and recovery takes over.

## What happens when things fail

| Failure | What happens | What the user sees | Proved in |
|---|---|---|---|
| Worker crashes before calling the handler | Lease expires, job runs again | Delay up to 150 s | M2 |
| Worker crashes after the handler succeeds | Job runs again, and the handler recognises it | Delay, no duplicate | M2, M6 |
| Worker freezes, then wakes | Its result is rejected | Nothing | M2 |
| Result can't be saved | Worker keeps trying until its lease ends | Possible repeat | M7 |
| Database stops | Submissions get `503`. Workers pause and reconnect, waiting up to 10 s between tries | Client must resubmit | M7 |
| Clients repeat too quickly | Only 20 requests run at once. The rest get `503` straight away, so the service can recover | Client must wait, then resubmit | M7 |
| Handler is down | Retries, then dead | Delay, then an alert | M2, M7 |
| Job always fails | Dead after 8 attempts, or at once for a permanent error | Shown as failed | M2, M7 |
| Many jobs arrive together | They wait in the queue. New ones are refused above the limit | Delay, then `429` | M7 |
| Service is restarted | Jobs finish or are returned | Short interruption | M3 |
| Client's connection drops while submitting | Client repeats with the same key | Nothing | M1 |
| Machine restarts | Docker starts everything again, and leases expire | A few minutes' delay | M4 |
| Machine is destroyed | Rebuild with Terraform and restore the backup | Up to 24 h of jobs lost | M4 |
| Machine's clock is wrong | Due times and leases stay consistent, as only PostgreSQL's clock is used. Signatures may be rejected | Failed attempts, then an alert | – |

## The target

**99% of due jobs start within 5 seconds, over 30 days.**

- **Counted:** every attempt, measured from when it became due to when it was claimed. After a crash, the due time is when recovery returns the job to the queue.
- **Not counted:** load tests and planned failures. Their dates are published beside the result.
- **Not covered:** how long handlers take, or whether they succeed.

At one generated job a minute, 30 days gives about 43,000 jobs, so up to 430 could start late. If more than half of that is used early, stop adding features and fix the cause.

Jobs still waiting must count too. Otherwise a complete stall would look perfect, because nothing would have started late. The check includes any job that is overdue now.
