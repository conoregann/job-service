-include .env

DATABASE_URL ?= postgres://jobs:jobs@localhost:5440/jobs?sslmode=disable
LISTEN_ADDR ?= localhost:8090
METRICS_ADDR ?= localhost:8092
API_KEYS ?= local:ed5a18fb8f807f996d649e379d3f35f39c543a91bdbf88c492f2ebd10d4df86c
# The SHA-256 of "local-password"
OPERATOR_PASSWORD_HASH ?= 03eecb1e5d33a976de28e01c5342da4827ba1f668774bb61fcad9c6fb4dd0ab5
HANDLER_ADDR ?= localhost:8091
HANDLER_SECRET ?= local-handler-secret
HANDLERS ?= {"demo.task": {"url": "http://$(HANDLER_ADDR)", "secret": "$(HANDLER_SECRET)"}}
TEST_DATABASE_URL ?= $(DATABASE_URL)
export DATABASE_URL LISTEN_ADDR METRICS_ADDR API_KEYS OPERATOR_PASSWORD_HASH HANDLER_ADDR HANDLER_SECRET HANDLERS TEST_DATABASE_URL

.PHONY: db handler run test test-claim check

db:
	docker compose up --detach --wait postgres

# A handler that fails on request. Run it beside the service.
handler:
	go run ./cmd/fake-handler

run:
	go run ./cmd/job-service

test:
	go test -race -timeout 2m ./...

# Repeats the claim tests, because a race can pass by luck.
test-claim:
	go test -race -run TestClaim -count=50 -failfast ./internal/postgres

check:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test -race -timeout 2m ./...
