# Email to Order integration

[Email to Order](https://github.com/conoregann/email-to-order) turns a customer's email into a draft order. It used to call Gemini while the user waited. It can now hand that work to the job service.

**Status:** live on the hosted demo since 23 December 2026.

## What changes for the user

| Before | After |
|---|---|
| The page waits for up to 30 seconds | The page returns at once and shows "Extracting" |
| A failure needs another click | Temporary failures retry on their own |
| Closing the page is risky | Work continues, and the draft is ready later |

The form is locked while extraction runs, so a result can't overwrite someone's typing. Staff can stop waiting and fill in the order by hand at any time.

## Flow

```mermaid
sequenceDiagram
    participant U as Staff
    participant E as Email to Order
    participant J as Job service
    participant G as Gemini
    U->>E: Extract this email
    E->>J: submit job with draft ID
    J-->>E: accepted
    E-->>U: Extracting
    J->>E: signed request
    E->>G: extract
    G-->>E: order details
    E-->>J: 200
    U->>E: check draft
    E-->>U: draft ready to review
```

## What the current code already does well

- Each extraction has an attempt ID, and repeating that ID doesn't call Gemini twice.
- No database transaction is held while waiting for Gemini.
- Results are discarded if staff changed the draft in the meantime.
- Usage limits are stored in the database.

## What changed there

| Finding | Why it matters | Change |
|---|---|---|
| The extract route needs a visitor's session cookie | The job service has no session | A separate route, `POST /api/internal/extractions`, checks the job signature |
| Repeating an attempt ID returns the old attempt **even if it failed** | Using the job ID as the attempt ID would make every retry do nothing | The attempt ID is made from the job ID **and** attempt number |
| Extraction is refused once the draft has moved past version 1 | A repeat after success would look like an error | The draft keeps the request ID that its job belongs to, and the route checks it first |
| Only one extraction can run on a draft, and an abandoned one expires after 45 seconds | A retry may arrive while the first is still running | The route returns `409`, so the job service waits and tries again |
| The page expects the finished draft in the reply | It now arrives later | The page checks the draft every three seconds |

## How the new route replies

These are checked in order, stopping at the first match.

| Situation | Reply | Job service |
|---|---|---|
| Signature is wrong or old | `401` | Dead. Alert, as the configuration is wrong |
| Draft was deleted, edited or confirmed, or staff stopped waiting | `200`, "no longer needed" | Succeeded |
| This request already succeeded | `200` | Succeeded |
| An extraction is running | `409` | Retry |
| Extraction is switched off | `422` | Dead. Alert, as the configuration is wrong |
| Daily or visitor limit reached | `200`, with the reason | Succeeded |
| Gemini timed out, is unavailable or is out of quota | `503` | Retry |
| Gemini refused, or returned unusable data | `200`, with the reason | Succeeded |
| Extraction worked | `200` | Succeeded |

The first plan made limits and refusals dead. They now succeed, because the job has done all it can: the draft shows what happened, and staff can continue by hand. A dead job sends an alert, so it should mean that **the operator** has something to fix.

If retries run out, no final request is sent. While a draft is waiting, its page therefore also asks the job service whether the job is dead.

Each retry that reaches Gemini counts towards the visitor's limit of five a day, because each one uses quota.

## Submitting safely

Saving the draft and submitting the job happen in two different systems, so one can succeed without the other.

1. Email to Order marks the draft as queued and saves a request ID.
2. It submits the job with the key `extract:<draft ID>:<request ID>`.
3. If there is no reply, it submits again with the same key.
4. If that also fails, it clears the request ID and staff see "Extraction couldn't start". If the job was saved after all, it no longer matches the draft and does nothing.

To check on a job, Email to Order submits it again with the same key and reads the status in the reply. If the job service lost the job, for example in a restore, this also puts it back.

Saving the job in Email to Order's own database first (an *outbox*) would be more robust. It isn't worth the extra code while a person is there to try again.

## Slow start

Its free host sleeps after 15 minutes without traffic. Waking took 83 seconds on 20 December 2026 and again on 23 December. The 120-second handler limit allows for both waking and extracting, with little to spare. If the first attempt times out, the retry usually finds it awake.

## Reaching it over IPv6

The server has no public IPv4 address, and Render has no IPv6 address. A Cloudflare address in front of the app, `orders.conor.studio`, has both, and is free. Cloudflare waits [up to 125 seconds](https://developers.cloudflare.com/fundamentals/reference/connection-limits/) for a reply, which is just longer than the handler limit.

## Tests

In Email to Order's own suite: repeats, a lost reply, wrong and old signatures, each kind of failure, retries running out, a draft that was edited, deleted or stopped, and an abandoned attempt. They run on SQLite and PostgreSQL.

Both projects running together, with a fake Gemini, on 23 December 2026:

| Test | Result |
|---|---|
| First request held for 85 seconds, like a sleeping host | Succeeded on the first attempt, after 87 seconds |
| First request held for 125 seconds, longer than the limit | Attempt 1 timed out. Attempt 2 succeeded, 130 seconds after submission |
| App killed during extraction, then restarted | Succeeded on the fourth attempt, after about a minute. Attempts 2 and 3 got `409` until the abandoned one expired |

Each left one set of order lines. The slow starts called Gemini once. The killed app called it twice, because its first answer was lost.

On the hosted demo that day, a real extraction with Gemini finished 3 seconds after its job was submitted, on the first attempt. Sending the same request again created no second job, and a second job for the same request changed nothing. Two tries to catch the demo asleep failed, because something had kept it awake, so waking it is **not yet shown live**.

## Turning it on

1. Add `orders.conor.studio` in Render and Cloudflare.
2. Run `deploy/connect-email-to-order.sh`. It makes the API key and signing secret, gives them to the server and keeps copies in the Mac's Keychain.
3. Merge this project's change, which adds the client and handler to the server.
4. Add the key, signing secret and Gemini key to Render, then merge Email to Order's change.
5. Remove the old path after two weeks without problems.

To turn it off, remove `JOB_SERVICE_URL` in Render. Extraction then runs while the user waits, as before.
