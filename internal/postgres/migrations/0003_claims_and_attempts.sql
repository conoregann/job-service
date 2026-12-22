-- Jobs left running by the previous version have no claim, so they start again.
UPDATE jobs SET status = 'queued' WHERE status = 'running';

ALTER TABLE jobs
    ADD COLUMN attempts         integer NOT NULL DEFAULT 0,
    ADD COLUMN max_attempts     integer NOT NULL DEFAULT 8,
    ADD COLUMN lease_token      uuid,
    ADD COLUMN lease_expires_at timestamptz,
    ADD COLUMN last_error       text,
    ADD CONSTRAINT jobs_claim_matches CHECK (
        (status = 'running') = (lease_token IS NOT NULL)
        AND (status = 'running') = (lease_expires_at IS NOT NULL)
    ),
    ADD CONSTRAINT jobs_attempts_limited CHECK (attempts BETWEEN 0 AND max_attempts);

-- Finds expired claims.
CREATE INDEX jobs_leases ON jobs (lease_expires_at) WHERE status = 'running';

-- One row for each claim.
CREATE TABLE job_attempts (
    job_id      uuid NOT NULL REFERENCES jobs ON DELETE CASCADE,
    number      integer NOT NULL,
    due_at      timestamptz NOT NULL,
    started_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    outcome     text,
    http_status integer,
    error       text,

    PRIMARY KEY (job_id, number),
    CONSTRAINT job_attempts_outcome_known CHECK (outcome IN ('succeeded', 'failed', 'expired', 'released')),
    CONSTRAINT job_attempts_finished_at_matches CHECK ((outcome IS NULL) = (finished_at IS NULL))
);
