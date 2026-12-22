# Email to Order integration

[Email to Order](https://github.com/conoregann/email-to-order) turns a customer's email into a draft order. Today it calls Gemini while the user waits. In milestone 6 it will hand that work to the job service.

This plan is based on its code as of 21 December 2026.

## What changes for the user

| Today | After |
|---|---|
| The page waits for up to 30 seconds | The page returns at once and shows "Extracting" |
| A failure needs another click | Temporary failures retry on their own |
| Closing the page is risky | Work continues, and the draft is ready later |

Staff can still fill in the order by hand at any time.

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

## What must change there

| Finding | Why it matters | Change |
|---|---|---|
| The extract route needs a visitor's session cookie | The job service has no session | Add a separate internal route that checks the job signature |
| Repeating an attempt ID returns the old attempt **even if it failed** | Using the job ID as the attempt ID would make every retry do nothing | Create the attempt ID from the job ID **and** attempt number |
| Extraction is refused once the draft has moved past version 1 | A repeat after success would look like an error | Store the job ID with the result, and check it first |
| Only one extraction can run on a draft, and an abandoned one expires after 45 seconds | A retry may arrive while the first is still running | Return `409`, so the job service waits and tries again |
| The page expects the finished draft in the reply | It will now arrive later | Check the draft every few seconds while it is extracting |

## How the new route replies

Check these in order, and stop at the first match.

| Situation | Reply | Job service |
|---|---|---|
| Signature is wrong or old | `401` | Dead. Alert, as the configuration is wrong |
| This job already succeeded | `200` | Succeeded |
| Draft was deleted, edited or confirmed | `200`, "no longer needed" | Succeeded |
| An extraction is running | `409` | Retry |
| Daily or visitor limit reached | `422` | Dead. The limit won't clear within the retry period |
| Extraction is switched off | `422` | Dead |
| Gemini timed out or is unavailable | `503` | Retry |
| Gemini refused, or returned unusable data | `422` | Dead. Staff continue by hand |
| Extraction worked | `200` | Succeeded |

When the job dies, the draft must show that extraction failed. The handler records this before it returns `422`. If retries run out, no final request is sent, so Email to Order also checks the job's status while a draft is waiting.

## Submitting safely

Saving the draft and submitting the job happen in two different systems, so one can succeed without the other.

1. Email to Order saves the draft and a request ID.
2. It submits the job with the key `extract:<draft ID>:<request ID>`.
3. If there is no reply, it submits again with the same key.
4. If that also fails, the draft stays editable and staff see "Couldn't start extraction. Try again".

Saving the job in Email to Order's own database first (an *outbox*) would be more robust. It isn't worth the extra code while a person is there to try again.

## Slow start

Its free host sleeps after 15 minutes without traffic. Render says waking takes about a minute, and 83 seconds was observed on 20 December 2026. The 120-second handler limit allows for both waking and extracting, with little to spare. If the first attempt times out, the retry usually finds it awake.

Extraction is also switched off on the hosted demo, so it must be enabled there, with its usage limits, before this can be shown working.

## Turning it on

1. Add the new route and tests, without using it.
2. Put the job service behind a setting. Leave the current route as the default.
3. Try it locally with fake Gemini replies, including a lost reply and a repeat.
4. Turn it on for the hosted demo.
5. Remove the old path after two weeks without problems.

**Done when:** the same job sent twice creates one Gemini call and one set of order lines, and an extraction submitted while the host is asleep finishes without anyone stepping in.
