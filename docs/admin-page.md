# Admin page

A small page that answers three questions: **Is it working? What is stuck? Why?** Built in milestone 5.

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
- How many jobs are waiting, running, succeeded and dead
- Age of the oldest overdue job
- Share of jobs that started within five seconds in the last 24 hours
- A note that the jobs shown are generated samples

**Jobs**
- Newest first, 50 to a page, filtered by status and kind
- Each row shows kind, status, attempts, age and latest error
- The filter is in the address, so a view can be shared

**Job details**
- Current state and when it is next due
- Every attempt, with its delay, duration, result and error
- **Retry** for the operator, on dead jobs only

**Login**
- One password, a 12-hour session and a log-out button

## Retrying

Retrying returns the *same* job to the queue, keeps its history and allows eight more attempts. It keeps the job's ID, so a handler that already did the work will recognise it.

If two people press **Retry** together, one succeeds and the other sees that the job is already queued.

## Every state needs a design

| State | What the page says |
|---|---|
| No jobs yet | "No jobs yet", with an example request |
| Nothing matches the filter | "No dead jobs", with a link to all jobs |
| Database unavailable | "Job data is unavailable right now", with status `503`. Never show zeros |
| Job deleted | "This job doesn't exist or has been deleted" |

## Quality

- Works with a keyboard, on a phone and without JavaScript
- Status is shown in words as well as colour
- Meets WCAG 2.2 AA contrast
- Times show the date and UTC, with the relative time beside them
- Pages refresh only when the visitor reloads. Automatic refresh can wait until someone needs it

## Left out

Editing payloads, submitting jobs by hand, bulk actions, charts and user management. Grafana covers charts.
