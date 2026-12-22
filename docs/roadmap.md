# Roadmap

**Now:** milestone 1. Jobs can be submitted and read, but not claimed, so none run yet.

Work on one milestone at a time, on its own branch. A milestone is finished when its "done when" line has been **shown**, and the documents match the code.

## 0. Foundation

- [x] Plan and design documents
- [x] Server with health checks and time limits
- [x] Database connection and migrations
- [x] `jobs` table with its basic rules
- [x] CI with real PostgreSQL

**Done when:** tests pass in CI.

## 1. Submit, claim and complete

- [x] API keys and clients
- [x] Submit a job, with safe repeats
- [x] Read a job
- [ ] Claim query, starting from a failing concurrency test
- [x] Worker loop with a stub handler
- [x] Limit on unfinished jobs

**Done when:** 20 workers claim 1,000 jobs exactly once each, 50 times in a row (`make test-claim`).

Until milestone 2, a failed job becomes dead at once, and a job stays `running` if its worker crashes.

## 2. Failures

- [ ] Claim tokens, expiry and the recovery loop
- [ ] `job_attempts`
- [ ] Signed requests to handlers, and rules for each reply
- [ ] Retry delays and dead jobs
- [ ] List and requeue
- [ ] Fake handler with controllable failures

**Done when:** a killed worker's job is recovered, and its late result is rejected.

## 3. Clean shutdown

- [ ] Stop claiming, then finish or hand back running jobs
- [ ] Correct order for closing the API, workers and database
- [ ] Restart test under load

**Done when:** five restarts under load lose no jobs.

## 4. Cloud

- [ ] Budget alert first
- [ ] Settle the [public address](infrastructure.md#the-public-address)
- [ ] Terraform for everything in Google Cloud
- [ ] Container image, HTTPS and secrets
- [ ] Deployment without stored keys, and a tested rollback
- [ ] Metrics, dashboard, alerts and outside uptime check
- [ ] Nightly backup and a timed restore
- [ ] Generated sample jobs, one a minute

**Done when:** a merge deploys itself, a test alert arrives and a backup has been restored.

The **30-day run** can start once this is stable, alongside milestones 5 to 7. Note the dates of every planned test.

## 5. Admin page

- [ ] Overview, job list and job details
- [ ] Sample-only view for visitors
- [ ] Login and retry
- [ ] Phone, keyboard and contrast checks

**Done when:** a visitor can view sample jobs, but only the operator can retry one.

## 6. Email to Order

- [ ] Changes listed in [Email to Order](email-to-order.md)
- [ ] Repeat, lost-reply and slow-start tests
- [ ] Enable it on the hosted demo

**Done when:** a repeated job creates only one extraction, even after a slow start.

## 7. Load and planned failures

- [ ] Load test on the cloud machine
- [ ] Each failure in [testing](testing.md#planned-failures)
- [ ] Fix the first bottleneck, then measure again

**Done when:** dated results are recorded, including any that miss the target.

## 8. Results

- [ ] 30-day result, with planned tests listed
- [ ] Incident report
- [ ] README results, screenshot and live link
- [ ] Checks in [security](security.md#before-going-public)

**Done when:** a stranger can understand, try and reproduce the main results from the README.

## Risks

| Risk | Likelihood | Effect | Response |
|---|---|---|---|
| 1 GB of memory isn't enough | Medium | Crashes | Measure early in milestone 4. Remove Alloy first |
| The public address can't be free | High | About $3.65 a month | Short IPv6 trial, then pay |
| Free limits change | Medium | Charges, or a move | Budget alerts. Terraform and Compose make moving easier |
| Concurrency tests pass by luck | Medium | Hidden bug | Repeat runs, and break the code on purpose |
| Low real use makes the results look weak | High | Less convincing | Say clearly that traffic is generated |
| Email to Order needs more changes than expected | Medium | Delay | It comes after the 30-day run starts, so it can't block it |
| The scope grows | High | Never finished | Check [what it won't do](requirements.md#what-it-wont-do) first |

## If time runs short

Cut in this order: charts, admin filters, then the hosted Email to Order demo. Keep the tests, deployment, failure tests and 30-day run, because they are the point of the project.
