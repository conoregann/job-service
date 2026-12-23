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

1. Use a separate database, or remove the test jobs afterwards.
2. Run the load generator on another machine, so it doesn't compete for the processor.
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

None yet. Add dated results here, including ones that miss the target.
