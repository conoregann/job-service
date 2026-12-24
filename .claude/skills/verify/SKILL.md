---
name: verify
description: "Check a change to the job service with the race detector and a real PostgreSQL, and try to break its promises. Use before calling any code or migration change done, but not for docs alone."
---

1. In a cloud session, start Docker first: `docker info >/dev/null 2>&1 || (nohup dockerd >/tmp/dockerd.log 2>&1 &)`. Then `make db`.
2. `make check`. It checks formatting, vets the code and runs every test with the race detector.
3. For claims, leases or retries, also run `make test-claim`, as a race can pass by luck.
4. For behaviour you can see, run `make handler` and `make run`, submit the job in the README, and watch it finish.
5. Try to break it: kill a worker mid-job, send the same job twice with different payloads, let a claim expire and then return the late result, read another client's job, stop the database.
6. Say what you ran and what it showed. `govulncheck` needs `vuln.go.dev`; if that is blocked, say that only CI checked it.
