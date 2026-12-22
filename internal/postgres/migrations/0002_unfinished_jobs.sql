-- Counts a client's unfinished jobs without reading its finished ones.
CREATE INDEX jobs_unfinished ON jobs (client) WHERE status IN ('queued', 'running');
