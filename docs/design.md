# Design

How the pages should look, and why. [Admin page](admin-page.md) says what they do.

> **Status: accepted and built on 23 December 2026.** The proposals are on a [private design canvas](https://claude.ai/artifact/XnGiDzKcRQGnnGKXXUWiGX).

## The problem

People reach this site from [conor.studio](https://conor.studio), and it looks like somebody else made it.

| Before | Why it fell short |
|---|---|
| A green banner fills the first screen | It is loudest when there is nothing to do |
| Avenir, navy and blue links | Nothing connects it to conor.studio |
| Every row repeats the full date | The useful part, the time, is hard to scan |
| A menu and a **Show** button to filter | Two steps for one choice |
| Green, amber, red and blue together | When everything has a colour, nothing stands out |
| Text and tables only | It never shows how the service works, which is the point of the project |

## What the references teach

| Reference | What we take | What we leave |
|---|---|---|
| conor.studio | Paper, ink, one orange, hairlines, a two-column grid, large light type, mono labels, the cube | The spinning wordmark, cursor effects and Three.js |
| Egan Studios | One image that is only ours. Movement needs a cause. Plain, specific words | Its type, its paper scene and its lack of an accent. They belong to that brand |
| Studio Platform | Calm tables, counts that lead somewhere, charts made of one mark per real thing | Its sidebar and panels. Three pages don't need them |

## Principles

1. **Show the real lifecycle.** The overview is the service's own state diagram, holding real numbers. Every state and every way between them is there, with its cause. If the code can't do it, the page doesn't draw it.
2. **Orange means a person is needed.** Inside a page, orange marks only trouble and the main link. The square in the site's name is the one exception. A healthy page is black and white.
3. **One mark is one attempt.** Outlined means it failed and solid means it succeeded, in the history, the list and the job page. On a timeline, its width is how long it took.
4. **Say it, then show it.** Each page opens with a plain sentence. The evidence follows.
5. **Show only what is true.** No invented figures, no decoration that looks like data, and never zeros when the database is down.
6. **Cut what the picture already says.** Labels are one to three words. Rules, limits and reasons belong on the job page or in these documents. A path that nothing has taken is dashed and has no number.
7. **Quiet by default.** Space before lines, and lines before boxes. Only the four states are boxed.

## The marks

| Mark | Meaning |
|---|---|
| Solid ink | Succeeded |
| Solid grey | Running |
| Ink outline | This attempt failed |
| Pale outline | Attempt not used |
| Dashed outline | Waiting |
| Solid orange | Needs a person |

They differ in fill or lightness as well as colour, and a word or number always says the same.

In the drawing, a solid line was used in the last 24 hours and a dashed one wasn't.

## Foundations

| | Light | Dark | Use |
|---|---|---|---|
| Paper | `#f7f7f4` | `#191918` | Background |
| Ink | `#242423` | `#edede7` | Text and succeeded marks |
| Muted | `#6b6b66` | `#a3a39b` | Labels. Darker than conor.studio's grey, to pass AA at small sizes |
| Line | `#c8c8c1` | `#41413b` | Hairlines |
| Accent | `#f04a17` | `#ff794d` | Marks only |
| Accent text | `#b93710` | `#ff946e` | Orange words, which need more contrast |

- **Type:** San Francisco on Apple devices, and the system's own font elsewhere. IBM Plex Mono, self-hosted, for labels and errors only.
- **Scale:** headings at 44 to 68 px in a light weight, introductions at 19, body at 15 to 16, labels at 13.
- **Grid:** two columns, sharing one line from the header down. One column below 896 px, with a drawing made for phones.
- **Theme:** follows the visitor's system setting.
- **Motion:** none at first. The page is a snapshot, so movement would suggest it is live.

## Directions considered

| Direction | Idea | Strength | Weakness |
|---|---|---|---|
| **Lifecycle** (recommended) | The real state diagram with live counts, above a timeline of recent jobs | Exact. Shows claims, retries, recovery and the operator's part | Asks more of a casual visitor, and needs its own layout for phones |
| Drawing | conor.studio's cubes: a queue, a worker and results | Quick to read, and closest to conor.studio | Rejected by Conor on 23 December 2026, for the reasons below |
| Index | conor.studio's project index, with statuses in place of projects | Simplest to build | Explains nothing new, and leaves the left side empty |
| Workbench | Studio Platform's admin: a sidebar, panels and a job beside the list | Best for working through many jobs | Looks like any admin tool, and is too much for three pages |

### Why Drawing fell short

It turned the system into a conveyor belt, and hid what makes it worth building:

- **One big worker.** There are ten, claiming jobs at the same time.
- **No claims or recovery.** A lost worker's job coming back is the project's main promise, and it was missing.
- **One kind of waiting.** A job that is due now and one waiting to retry looked the same.
- **"8 tries used" as the only way to fail.** A permanent error stops a job at once.
- **No way back.** The operator's retry wasn't shown.
- **Fading cubes that counted nothing,** which breaks principle 5.

The cube drawing stays on conor.studio, where it is an illustration and not a report.

## Limits we keep

- Rendered on the server, with **no JavaScript** ([decision 10](decisions.md#10-render-the-admin-page-on-the-server)).
- The strict content security policy stays. The only addition is `font-src 'self'`, for the one self-hosted font.
- No inline `style` attributes, because that policy blocks them. Positions are SVG attributes.
- Visitors see sample jobs only. Every new query uses the same filter.
- WCAG 2.2 AA, 320 px screens, and 44 px targets for navigation on phones.

## What was built

- [x] Colours, type, header and footer
- [x] Overview: the lifecycle and the timeline
- [x] Jobs, job page, login, errors and empty states
- [x] Trouble states: a lost worker, a job that needs a person, and a retry by hand
- [x] 320 to 1,280 px, light and dark, by keyboard, with contrast calculated
- [ ] Safari, Firefox and a screen reader
- [ ] Page times on the server

## Known limits

- **One long job squeezes the timeline.** Every job shares a scale, so a job that has waited an hour makes the quick ones look tiny. That is accurate, but hard to read.
- **Other systems don't get Inter,** as they do on conor.studio. It would add a second font file.
