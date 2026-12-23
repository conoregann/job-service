# Decisions

Each entry gives the choice, the main alternative and what would change our mind. Mark an old decision as replaced instead of deleting it.

| # | Decision | Status |
|---|---|---|
| [1](#1-write-it-in-go) | Write it in Go | Accepted |
| [2](#2-use-postgresql-as-the-queue) | Use PostgreSQL as the queue | Accepted |
| [3](#3-run-jobs-at-least-once) | Run jobs at least once | Accepted |
| [4](#4-call-handlers-over-http) | Call handlers over HTTP | Accepted |
| [5](#5-use-fixed-leases) | Use fixed leases | Accepted, build in milestone 2 |
| [6](#6-check-for-work-on-a-timer) | Check for work on a timer | Accepted, build in milestone 1 |
| [7](#7-one-program-on-one-machine) | One program on one machine | Accepted |
| [8](#8-use-google-cloud) | Use Google Cloud | Accepted |
| [9](#9-write-a-small-migration-runner) | Write a small migration runner | Accepted |
| [10](#10-render-the-admin-page-on-the-server) | Render the admin page on the server | Accepted, build in milestone 5 |
| 11 | How to handle the [public address](infrastructure.md#the-public-address) | **Open**, decide in milestone 4 |
| [12](#12-make-the-pages-part-of-conorstudio) | Make the pages part of conor.studio | Accepted |

## 1. Write it in Go

**Why:** many workers waiting on network calls suits Go well. It builds to one small file and uses little memory, which matters on a 1 GB machine.

**Instead of:** TypeScript, which would be faster to start with but typically needs more memory.

**Cost:** a new language to learn, so early milestones will be slower.

## 2. Use PostgreSQL as the queue

**Why:** saving a job and changing its state happen in one transaction. There is one system to run, back up and understand. `SKIP LOCKED` lets workers claim different jobs without waiting for each other.

**Instead of:** Redis or a managed queue. Redis is faster, but needs care to avoid losing jobs. A managed queue would hide the part this project sets out to build.

**Reconsider if:** load tests show that the queue table is the limit, and a larger machine doesn't fix it.

## 3. Run jobs at least once

**Why:** when a worker disappears, there is no way to know if its handler finished. Trying again is safe if handlers recognise repeats. Not trying again could lose work.

**Instead of:** at most once, which is simpler but loses jobs.

**Cost:** every handler has to deal with repeats.

## 4. Call handlers over HTTP

**Why:** Email to Order is written in Python and runs elsewhere. HTTP lets each app keep its own code, data and secrets, and any language can be used.

**Instead of:** Go functions inside the service, which would mean rewriting the extraction. Letting apps fetch their own jobs was also considered, but each would need a worker running all the time, and the free host sleeps.

**Cost:** handlers must be reachable from the internet, so requests are signed.

## 5. Use fixed leases

**Why:** handlers have a time limit, so a lease slightly longer than that always outlives a healthy attempt. There is nothing to renew.

**Instead of:** short leases renewed by a heartbeat. That recovers faster, but adds another loop that can fail.

**Cost:** recovery can take up to 150 seconds.

**Reconsider if:** a handler needs more than a few minutes, or recovery must be faster.

## 6. Check for work on a timer

**Why:** free workers look for jobs twice a second, and straight away after finishing one. That comfortably fits a five-second target, and always notices retries that have become due.

**Instead of:** PostgreSQL notifications. They cut the delay, but can be missed during a reconnect, so a timer would still be needed.

**Reconsider if:** idle checks use a noticeable share of the processor.

## 7. One program on one machine

**Why:** it is the simplest thing to deploy and fits the free machine. Claims already work across several copies, so workers can be separated later without a redesign.

**Instead of:** separate API and worker services, which would use more memory for no benefit at this size.

**Cost:** a machine failure or release interrupts everything.

## 8. Use Google Cloud

**Why:** its small free machine has no fixed end date, so a 30-day run and a longer demo are possible.

**Instead of:** AWS. As of 21 December 2026, its free plan for new accounts ends after six months or when the credits run out.

**Cost:** 1 GB of memory, US regions only, and a public address that isn't free.

## 9. Write a small migration runner

**Why:** the need is small: apply numbered SQL files in order, once each, under a lock. That is about 50 lines, with a test.

**Instead of:** a migration library, which adds a dependency and features we don't plan to use.

**Reconsider if:** we need migrations that can't run in a transaction, such as building an index without blocking writes.

## 10. Render the admin page on the server

**Why:** a few read-mostly pages and one button don't need a separate app. There is no second build, no public data API and less to secure.

**Instead of:** React, which would suit a more interactive tool.

## 12. Make the pages part of conor.studio

**Why:** visitors arrive from conor.studio, and these pages are how most of them judge the project. Sharing its paper, type and grid makes them one body of work. The overview shows the real job lifecycle with live numbers, so the page explains the system without simplifying it. See [design](design.md).

**Instead of:** a look of its own, which is what we have now. An admin layout like Studio Platform's was also considered, but three pages don't need a sidebar.

**Cost:** a font file to serve, one more rule in the content security policy, new queries for the overview, and a separate layout for phones. Changes to conor.studio's look won't arrive here by themselves.

**Reconsider if:** the pages become a daily tool for several people. The admin layout would then suit them better.
