CREATE TABLE jobs (
    id              uuid PRIMARY KEY DEFAULT uuidv7(),
    client          text NOT NULL,
    kind            text NOT NULL,
    payload         jsonb NOT NULL,
    idempotency_key text NOT NULL,
    status          text NOT NULL DEFAULT 'queued',
    run_at          timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now(),
    finished_at     timestamptz,

    CONSTRAINT jobs_key_unique UNIQUE (client, idempotency_key),
    CONSTRAINT jobs_status_known CHECK (status IN ('queued', 'running', 'succeeded', 'dead')),
    CONSTRAINT jobs_payload_object CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT jobs_finished_at_matches CHECK ((status IN ('succeeded', 'dead')) = (finished_at IS NOT NULL))
);

-- Finds the next due job. Finished jobs leave this index, so it stays small.
CREATE INDEX jobs_due ON jobs (run_at, id) WHERE status = 'queued';
