# Documentation

Start with the [outline](outline.md), then read [architecture](architecture.md) and [reliability](reliability.md). Those three explain most of the project.

## Plan

| Document | Question it answers |
|---|---|
| [Outline](outline.md) | What are we building, and in what order? |
| [Requirements](requirements.md) | Who is it for, and what must it do? |
| [Roadmap](roadmap.md) | What is done, what is next and what could go wrong? |
| [Decisions](decisions.md) | Why this option and not another? |

## How it works

| Document | Question it answers |
|---|---|
| [Architecture](architecture.md) | What are the parts, and how does a job move through them? |
| [Data model](data-model.md) | What is stored, and which rules does the database enforce? |
| [API](api.md) | How do clients submit jobs, and how do handlers receive them? |
| [Reliability](reliability.md) | What happens when something fails? |
| [Security](security.md) | What could be attacked, and what protects it? |

## Pages

| Document | Question it answers |
|---|---|
| [Admin page](admin-page.md) | What can visitors and the operator see and do? |
| [Design](design.md) | How should the pages look, and why? |

## Running it

| Document | Question it answers |
|---|---|
| [Infrastructure](infrastructure.md) | Where does it run, how is it deployed and what does it cost? |
| [Operations](operations.md) | How do we know it is healthy, and what do we do when it isn't? |
| [Testing](testing.md) | How do we prove each promise? |
| [Email to Order](email-to-order.md) | What must change for the first real user? |

## Keeping these useful

- The [roadmap](roadmap.md) says what is built and what is still planned.
- Change the document in the same commit as the behaviour it describes.
- Mark numbers as **target**, **estimate** or **measured**. A measured number needs a date, a machine and a way to repeat it.
- When a decision changes, add a new entry to [decisions](decisions.md) and mark the old one as replaced.
