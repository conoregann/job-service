# Security

The service accepts requests from the internet and makes requests to other systems, so both directions need care. It holds no real customer data: all demo jobs are made up.

## What needs protecting

| Asset | Harm if lost |
|---|---|
| API keys | Someone submits jobs as a client |
| Handler signing secrets | Someone sends fake jobs to a client app |
| Operator login | Someone retries jobs or reads their details |
| Cloud access | Someone runs up a bill or destroys the service |
| Job payloads and errors | Private details leak through the admin page or logs |

## Threats and protections

| Threat | Protection | Milestone |
|---|---|---|
| Guessed or stolen API key | Long random keys, stored only as SHA-256 hashes, compared in constant time and replaceable without downtime | 1 |
| One client reads another's jobs | Every query filters by the client from the key. Another client's job returns `404` | 1 |
| SQL injection | Values are always passed as parameters | 1 |
| Oversized or slow requests | 64 KB body limit and time limits on every stage of a request | 0–1 |
| A client floods the queue | Limit on unfinished jobs per client | 1 |
| The service is tricked into calling an internal address | Handler addresses come only from configuration, and redirects are refused | 2 |
| Fake or replayed job requests | Signed ID, attempt, time and body, with a five-minute limit. Handlers ignore repeats of a finished job | 2 |
| Script injection through payloads or errors | Go's `html/template` escapes output, plus a strict content security policy | 5 |
| Forged admin action from another site | `SameSite=Strict` cookie and Go's built-in cross-origin check | 5 |
| Guessed operator password | Long random password and limited login attempts | 5 |
| Stolen deployment credentials | No stored cloud key. GitHub gets short-lived access, limited to this repository's `main` branch | 4 |
| Vulnerable dependency or base image | `govulncheck` in CI, few dependencies and a minimal image | 0, 4 |
| Exposed database or metrics | Neither has a public port | 4 |
| SSH attacks | SSH only through Google's identity-aware proxy | 4 |

## Secrets

- Never commit secrets. `.env` is ignored, and `.env.example` holds local placeholders only.
- Production secrets live together in one Secret Manager secret, `job-service-settings`. Terraform creates it empty. [A script run by hand](../deploy/create-settings.sh) fills it, [another](../deploy/add-grafana.sh) adds the Grafana token and [a third](../deploy/connect-email-to-order.sh) adds Email to Order's key and signing secret, so the values never reach Terraform's state file.
- The sample jobs' API key is made afresh by each release and isn't stored anywhere else.
- Rotate signing secrets by letting handlers accept the old and new secret for a short time.
- Never log authorisation headers, signatures, payloads or full handler responses.

## Personal data

Payloads should contain **IDs, not content**. Email to Order sends a draft ID and a request ID, and keeps the customer's email in its own database. This limits what a leak could expose, and means deletion happens in one place.

Gemini's free tier may use submitted content to improve Google's products. Only made-up orders go through it.

## Access inside Google Cloud

| Identity | May do |
|---|---|
| Machine | Read its own secrets, pull images, add backups. It can't delete or overwrite backups |
| GitHub deployment | Push images, and sign in to this one machine as an administrator. It works only from this repository's `main` branch. **Anyone who can change `main` can therefore control the machine and read its secrets** |
| Operator | Everything, with two-step verification |

## Accepted risks

| Risk | Why it is acceptable |
|---|---|
| One operator account and no detailed audit log | There is one operator |
| No protection against a large denial-of-service attack | The service can be turned off, and has no critical users |
| Anyone with full access to the machine can read its secrets | Separating them needs infrastructure this project doesn't justify |

## Before going public

- [ ] Search the whole Git history for secrets
- [ ] Confirm that no port on the server answers from outside, and that the tunnel exposes only the API and admin page
- [ ] Try another client's job ID, an altered signature and an old timestamp
- [ ] Submit `<script>` in every field shown on the admin page
- [ ] Confirm that logs contain no keys or payloads
