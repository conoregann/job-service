-- Finds dead jobs, newest first, without reading the many that succeeded.
CREATE INDEX jobs_dead ON jobs (id) WHERE status = 'dead';
