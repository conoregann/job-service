# Roadmap

**Now:** the service runs on Google Cloud. Email to Order has used it for real extractions since 23 December 2026. Milestone 7, load and planned failures, is under way.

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
- [x] Claim query, starting from a failing concurrency test
- [x] Worker loop with a stub handler
- [x] Limit on unfinished jobs

**Done when:** 20 workers claim 1,000 jobs exactly once each, 50 times in a row (`make test-claim`).

## 2. Failures

- [x] Claim tokens, expiry and the recovery loop
- [x] `job_attempts`
- [x] Signed requests to handlers, and rules for each reply
- [x] Retry delays and dead jobs
- [x] List and requeue
- [x] Fake handler with controllable failures

**Done when:** a killed worker's job is recovered, and its late result is rejected.

## 3. Clean shutdown

- [x] Stop claiming, then finish or hand back running jobs
- [x] Correct order for closing the API, workers and database
- [x] Restart test under load

**Done when:** five restarts under load lose no jobs.

## 4. Cloud

- [x] Budget alert first
- [x] Settle the [public address](infrastructure.md#the-public-address)
- [x] Terraform for everything in Google Cloud
- [x] Container image, HTTPS and secrets
- [x] Deployment without stored keys, and a tested rollback
- [x] Metrics, dashboard, alerts and outside uptime check
- [x] Nightly backup, restored on the server
- [x] Timed restore to an empty machine
- [x] Generated sample jobs, one a minute

**Done when:** a merge deploys itself, a test alert arrives and a backup has been restored.

The **30-day run** started on 23 December 2026, alongside milestones 5 to 7. Note the dates of every planned test.

## 5. Admin page

- [x] Overview, job list and job details
- [x] Sample-only view for visitors
- [x] Login and retry
- [x] Phone, keyboard and contrast checks

**Done when:** a visitor can view sample jobs, but only the operator can retry one.

## 6. Email to Order

- [x] Changes listed in [Email to Order](email-to-order.md)
- [x] Repeat, lost-reply and slow-start tests
- [x] Enable it on the hosted demo
- [ ] See a job wake the hosted demo. So far a slow start has only been tested locally

**Done when:** a repeated job creates only one extraction, even after a slow start.

## 7. Load and planned failures

- [x] Load test on the cloud machine
- [x] Each failure in [testing](testing.md#planned-failures)
- [x] Survive a flood of repeated requests, and slow jobs that hold every worker
- [ ] Measure again on the server, and repeat the database stop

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
| The public address can't be free | High | About $3.65 a month | Short IPv6 trial before considering paying |
| Free limits change | Medium | Charges, or a move | Budget alerts. Terraform and Compose make moving easier |
| Concurrency tests pass by luck | Medium | Hidden bug | Repeat runs, and break the code on purpose |
| Low real use makes the results look weak | High | Less convincing | Say clearly that traffic is generated |
| Email to Order needs more changes than expected | Medium | Delay | It comes after the 30-day run starts, so it can't block it |
| The scope grows | High | Never finished | Check [what it won't do](requirements.md#what-it-wont-do) first |

## If time runs short

Cut in this order: charts, admin filters, then the hosted Email to Order demo. Keep the tests, deployment, failure tests and 30-day run, because they are the point of the project.
