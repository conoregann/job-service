# Admin page

A small page that answers three questions: **Is it working? What is stuck? Why?** Built in milestone 5 and redesigned after it, in [`internal/adminpage`](../internal/adminpage). [Design](design.md) says how it looks, and why.

## Who sees what

| | Visitor | Operator |
|---|---|---|
| Counts and recent health | Sample jobs only | Everything |
| Job list and details | Sample jobs only | Everything |
| Payloads | Sample jobs only | Everything |
| Retry a dead job | No | Yes |

Visitor pages query only the sample client's jobs. The filter is in the query and not the template, so a display mistake can't reveal real jobs.

## Pages

**Overview**
- The answer in one sentence: everything is running, jobs are late, or some need a person
- The life of a job as a drawing. Boxes count the jobs in each state now, and lead to them. Lines count what happened in the last 24 hours
- The share of attempts in the last 24 hours that started on time, which means within five seconds
- The latest eight jobs on one timeline, with every attempt

**Jobs**
- Newest first, 50 to a page, under the date they were submitted. Status and kind are links, with a count beside each status
- Each row shows kind, status, attempts, age and latest error. The operator also sees the client
- Only the operator can choose from a list of kinds, because the names could reveal other clients
- The filter is in the address, so a view can be shared

**Job details**
- Where the job has got to, in one sentence, with when it is next due
- A timeline, then every attempt with its delay, duration, result and error
- **Retry** for the operator, on dead jobs only

**Login**
- One password, a 12-hour session and a log-out button
- Five wrong passwords from one address block it for up to a minute
- Sessions are kept in memory, so a release logs the operator out

## How moves are counted

Each attempt started in the last 24 hours is counted on one line at most:

| Line | Attempts |
|---|---|
| Succeeded | The handler said yes |
| Retry | Failed, or handed back when the service stopped, with attempts left |
| Worker lost | The claim expired, with attempts left |
| Gave up | The last attempt of a job that then needed a person |

**Retried by hand** isn't recorded. It is worked out from the extra attempts that a retry adds, so a job retried twice shows only its latest one.

The pages say "needs a person" where the API and database say `dead`.

## Retrying

Retrying returns the *same* job to the queue, keeps its history and allows eight more attempts. It keeps the job's ID, so a handler that already did the work will recognise it.

If two people press **Retry** together, one succeeds and the other sees that the job is already queued.

## Every state needs a design

| State | What the page says |
|---|---|
| No jobs yet | "No jobs yet", with an example request |
| Nothing matches the filter | "No jobs need a person", with a link to all jobs |
| Database unavailable | "Job data is unavailable right now", with status `503`. Never show zeros |
| Job deleted | "This job doesn't exist or has been deleted" |

## Quality

- Works with a keyboard, on a phone and without JavaScript
- Status is shown in words as well as colour
- Meets WCAG 2.2 AA contrast
- Times show the date and UTC, with the relative time beside them
- Pages refresh only when the visitor reloads. Automatic refresh can wait until someone needs it

Checked on 23 December 2026 in Chromium at 320, 390, 960 and 1,280 pixels, in light and dark, by keyboard and with calculated contrast. It hasn't been tried with a screen reader, or in Safari or Firefox.

**Measured** the same day on a Mac, with 100,000 jobs in a local database: about 80 ms for the overview, 50 ms for the job list and 4 ms for one job. The server is much slower than the Mac, so time it there too.

## Password

`deploy/set-operator-password.sh` makes a new password, keeps it in the Mac's Keychain and gives the server only its hash. It takes effect at the next release. Locally the password is `local-password`.

## Left out

Editing payloads, submitting jobs by hand, bulk actions, charts of trends and user management. Grafana covers trends.
