# Testing

Each promise needs a test that would fail if the promise were broken. The hard parts of this project involve timing and concurrency, so most tests run against **real PostgreSQL**. A fake database would hide exactly the mistakes that matter.

## Levels

| Level | Covers | Runs |
|---|---|---|
| **Unit** | Retry delays, signatures, reply handling, input checks | Every change |
| **Database** | Claims, leases, repeats, migrations | Every change |
| **Service** | API to worker to fake handler | Every change |
| **Planned failure** | Killed workers, stopped database, restarts | Locally, then on the real machine |
| **Load** | Sustained speed and start delay | By hand, with results recorded |

CI also checks formatting, runs `go vet`, the race detector and `govulncheck`.

## Tests that matter most

| Promise | Test | Milestone |
|---|---|---|
| One claim at a time | 20 workers claim 1,000 jobs. Each job is claimed exactly once, and none is missed | 1 |
| Repeats are safe | 20 identical submissions at once create one job. A changed payload is refused | 1 |
| Clients are separate | One client can't read another's job | 1 |
| Crashed work is recovered | Kill the worker process mid-job. Another completes the job | 2 |
| Late results are rejected | Let a claim expire, let another worker take over, then submit the first result | 2 |
| Retries end | A job that always fails becomes dead after exactly eight attempts | 2 |
| Permanent errors stop | A `422` makes the job dead after one attempt | 2 |
| Restarts lose nothing | Restart five times under load. Every accepted job succeeds on its first attempt | 3 |
| Releases can be undone | The previous version passes its checks on the new database schema | 4 |
| Visitors see samples only | Request every page and job ID without logging in | 5 |

### Making timing tests reliable

- Set due and expiry times in the database. Don't wait for real time to pass.
- Start concurrent workers together from one signal, so they really do race.
- Never use `sleep` to wait for a result. Check for the condition, with a time limit.
- Run concurrency tests 50 times before trusting them.
- **Break the code on purpose once.** Remove `SKIP LOCKED` or the token check, and confirm the test notices.

## Fake handler

A small server that can succeed, fail a set number of times, always fail, respond slowly, drop the connection, or do the work and then lose the reply. It records every job ID it receives, so tests can count repeats.

The payload of a `demo.task` job chooses what happens:

| Field | Effect |
|---|---|
| `delay_ms` | Wait before answering |
| `fail_times` | Fail this many attempts, then succeed |
| `status` | Status to fail with. Normally `503` |
| `drop` | Close the connection instead of sending that status |
| `lose_reply` | Do the work, then close the connection |

The same handler powers the public samples and load tests, so neither uses paid services. On the server, one sample job is submitted each minute as the client `samples`. In every ten, one fails once, one fails twice and one takes 8 seconds, but all succeed in the end.

## Load test

**Question:** what sustained rate can this machine handle while 99% of jobs start within five seconds?

1. Use a separate copy of the service, with its own database. On the server, [`load-target.sh`](../deploy/load-target.sh) starts and removes one.
2. Run the load generator, [`cmd/load-test`](../cmd/load-test/main.go), on another machine if the connection is steady. The runs on the server used the server itself, because the connection from outside kept dropping. The generator took about 1% of the processor. It keeps sending at the chosen rate even when replies are slow, and prints the ID of every accepted job.
3. Raise the rate in steps, holding each for at least 10 minutes.
4. Stop at the first step that misses the target. The previous step is the result.
5. Repeat it three times, and report the middle result.

**Record:** commit, date, machine, PostgreSQL version, worker count, handler time, rate, start delay (50%, 95%, 99%), processor, memory and what limited it.

Report results from a laptop and from the cloud machine separately.

## Planned failures

For each one: write down what should happen, cause the failure under steady load, then compare.

| Failure | Expected | Measure |
|---|---|---|
| Kill the service | Running jobs recover within 155 seconds | Lost jobs, repeated jobs, recovery time |
| Stop PostgreSQL for 60 seconds | Submissions get `503`, then work resumes without a restart | Time from database return to first claim |
| Handler always fails | Dead after eight attempts, and other jobs continue | Delay to other jobs |
| Handler takes 120 seconds | All workers become busy and the queue grows | Where the start target breaks |
| Fill the disk, **locally only** | Clear errors and no damaged data | Recovery steps |

**No lost jobs** is checked by comparing the IDs the client was given with the jobs in the database. A count alone could hide one lost job and one duplicate.

## Results

### On the server, 24 December 2026

The free `e2-micro` machine with PostgreSQL 18, version `149a5df`, 10 workers. A separate copy of the service was tested beside the real one. Each job's handler takes 0.4 seconds, and each step lasted 10 minutes.

**Result: 18 jobs a second,** in three runs out of three.

| Jobs a second | Runs | Start delay 50% / 99% / longest | Started within 5 s | Processor |
|---|---|---|---|---|
| 12 | 1 | 0.05 / 0.11 / 0.16 s | 100% | 12% |
| 15 | 1 | 0.05 / 0.10 / 0.18 s | 100% | 13% |
| **18** | 3 | 0.05 / 0.13 / 0.24 s | **100%** in every run | 14–15% |
| 20, first run | 1 | 0.06 / 2.9 / 3.0 s | 100%, but slowing at the end | 17% |
| 20, second run | 1 | 13 / 33 / 33 s | **16%** | 26% |
| 22 | 1 | 60 / 106 / 106 s | **1%** | 28% |

No job was lost in any run. The limit was the processor. This machine may use [a quarter of one processor on average](https://docs.cloud.google.com/compute/docs/general-purpose-machines), which shows here as 12.5% of two. It can go faster for a while, then it is slowed down. The first run at 20 lasted 7 minutes before that happened, which is why short tests are misleading here.

**Planned failures**

| Failure | Result | As expected? |
|---|---|---|
| Kill the service, at 10 jobs a second | 4 jobs were running. All ran again within 153 seconds. 600 accepted, 0 lost | Yes |
| 9 jobs that take 60 seconds | Other jobs all started within 0.5 seconds | Yes |
| 10 jobs that take 60 seconds | **No** other job started within 5 seconds, and the longest wait was 59 seconds | Yes |
| 100 jobs that always fail, beside 2 good jobs a second | Each was dead after exactly eight attempts, 12 to 19 minutes after it was submitted. All 1,800 good jobs started within 0.5 seconds | Yes |
| Public address offline for 8 minutes | The alert opened after 7 minutes 28 seconds, and closed after the address returned | Yes |
| Stop PostgreSQL for 60 seconds | **The server was overloaded for 47 minutes, including the real service.** See below | **No** |

**What went wrong.** The database was down for nearly two minutes, because the machine was slow to start it. The load generator repeated every refused job once a second, and each request waited up to 5 seconds for the database before failing. Over 21,000 failed. When the database returned, those requests kept the processor busy, memory ran short, and the machine spent its time swapping. It recovered after the test was stopped by hand and the metrics program restarted.

The real service lost no accepted job. From 17:22 to 18:09 UTC, 3 jobs started more than 5 seconds late, about 20 sample jobs weren't submitted, and pages were at times unavailable. These minutes are a planned test, so they don't count towards the 30-day target.

**What changed because of it**

| Change | Before | After |
|---|---|---|
| At most 20 requests in progress. The rest are refused at once | A request during a frozen database took 5 seconds to fail | Under 1 millisecond |
| 50 workers | 10 slow jobs blocked everything | It takes 50 |
| Workers take turns to look for jobs | 0.14 s of processor time every 10 idle seconds | 0.02 s, even with 50 workers |
| Connections to handlers are reused | 1.5 s of processor time for 300 jobs, with the database | 1.3 s |
| The load generator waits longer after each failure | Once a second | Up to 30 seconds |

The times are from a laptop with PostgreSQL 15. **The server hasn't been measured again yet.**

### On a laptop, 23 December 2026

An Apple laptop with PostgreSQL 18 in Docker, commit `ba3100c`, 10 workers. The handler takes 0.4 seconds unless stated. These runs are short, to try the method before using the server.

**Rate**

| Workers | Jobs a second | Run | Start delay 50% / 95% / 99% | Started within 5 s |
|---|---|---|---|---|
| 10 | 20 | 20 s | 0.06 / 0.19 / 0.30 s | 100% |
| 10 | 30 | 20 s | 2.3 / 4.5 / 4.7 s, **still growing** | 100%, but only 24.4 started each second |
| 50 | 100 | 20 s | 0.34 / 0.97 / 1.0 s | 100% |

The first limit is the number of workers. Each one waits for its handler, so 10 workers can start at most 25 jobs a second that take 0.4 seconds.

**Planned failures**

| Failure | Result | As expected? |
|---|---|---|
| Kill the service, at 15 jobs a second | 6 jobs were running. All ran again within 151 seconds. 900 accepted, 0 lost | Yes |
| Stop PostgreSQL for about 60 seconds | Submissions got `503`. Work resumed 6 seconds after it returned, without a restart. 1,000 accepted, 0 lost | Yes |
| 100 jobs that always fail, beside 2 good jobs a second | Each was dead after exactly eight attempts, 11 to 19 minutes after it was submitted. All 1,800 good jobs started within 5 seconds and succeeded | Yes |
| 9 jobs that take 60 seconds | Other jobs all started within 0.5 seconds | Yes |
| 10 jobs that take 60 seconds | Every worker was busy, and **no** other job started within 5 seconds | Yes |
| Fill the disk | Submissions got `503`, or were saved while a little space was left. Work resumed by itself once space was freed. 600 accepted, 0 lost | Yes |

No job was saved twice in any of them. The 6 jobs that were running when the service was killed did run twice, as [promised](reliability.md#the-promise).

During the always-failing test, building a Docker image on the same laptop stalled the database for a few seconds. Ten submissions got `503` and were accepted when repeated, and 3 attempts were recovered after their claims expired.
