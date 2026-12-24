# Requirements

## The problem

Some work is too slow or unreliable to do while a user waits. Reading an order with an AI model can take 30 seconds, and the model may be unavailable. Doing that inside a web request means slow pages, and work that disappears if the server restarts.

This service takes responsibility for that work. Once it accepts a job, the job either succeeds or stays visible as failed.

## Who uses it

| User | Needs |
|---|---|
| **Client app**, first Email to Order | Hand over a job quickly, submit it safely twice, and find out what happened |
| **Handler**, the code that does the work | Know that a request is genuine, and recognise a repeat |
| **Operator** | See what is stuck and why, get told about problems, and retry a job |
| **Visitor** | Understand what the service does without an account |

## What it must do

| ID | Requirement | Milestone |
|---|---|---|
| F1 | Accept a job over HTTP and save it before confirming | 1 |
| F2 | Return the original job when the same request is sent again | 1 |
| F3 | Report a job's current state | 1 |
| F4 | Let only one worker hold a job at a time | 1 |
| F5 | Recover a job whose worker has disappeared | 2 |
| F6 | Retry temporary failures with increasing delays | 2 |
| F7 | Stop after a set number of attempts and keep the job for review | 2 |
| F8 | Reject a result from a worker that has lost its claim | 2 |
| F9 | Finish or hand back running jobs before stopping | 3 |
| F10 | Let the operator return a dead job to the queue | 5 |
| F11 | Keep a record of every attempt | 2 |

## How well it must do it

| ID | Target | How it is checked |
|---|---|---|
| Q1 | 99% of due jobs start within 5 seconds, over 30 days | Query over recorded attempts |
| Q2 | No accepted job is lost when a worker or the service stops | Planned failure tests |
| Q3 | 99% of valid submissions are confirmed within 300 ms, measured on the server | Request metrics |
| Q4 | At most 24 hours of data lost if the machine is destroyed | Nightly backup |
| Q5 | Service restored on a new machine within 1 hour | Timed restore |
| Q6 | No cloud charges in normal use, except possibly the [public address](infrastructure.md#the-public-address) | Monthly billing check |

All of these are **targets**. Q5 was met on 23 December 2026: a restore to an empty server took 5 minutes 44 seconds. Q2 is being [tested](testing.md#results). The others need the 30-day run.

## What it won't do

| Left out | Why | Reconsider when |
|---|---|---|
| Exactly-once execution | It can't be guaranteed when the work happens on another system | Never. Handlers must cope with repeats |
| Strict ordering | Retries and several workers break it | A real client needs it |
| Scheduled or repeating jobs | A different problem, with its own edge cases | A client needs more than a simple timer |
| Workflows and dependencies between jobs | It would become a much larger product | Never in this project |
| Separate queues and priorities | One queue is enough for one client | A slow kind of job delays the others |
| High availability | A free setup has one machine | Downtime starts to matter to a real user |

## Assumptions

- There are only a few clients, and all are trusted enough to hold an API key.
- Payloads are small and contain references, not documents.
- Handlers finish within two minutes.
- Most traffic during the 30-day run is generated. Results must say so.
