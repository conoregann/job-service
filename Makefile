-include .env

DATABASE_URL ?= postgres://jobs:jobs@localhost:5440/jobs?sslmode=disable
LISTEN_ADDR ?= localhost:8090
TEST_DATABASE_URL ?= $(DATABASE_URL)
export DATABASE_URL LISTEN_ADDR TEST_DATABASE_URL

.PHONY: db run test check

db:
	docker compose up --detach --wait postgres

run:
	go run ./cmd/job-service

test:
	go test -race ./...

check:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test -race ./...
