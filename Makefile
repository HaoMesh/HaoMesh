SHELL := /bin/sh
.DEFAULT_GOAL := help

GOFMT := $(shell go env GOROOT)/bin/gofmt

.PHONY: help migrate-up migrate-down migrate-version test lint build run-api run-worker run-gateway web-build web-lint web-test ci ci-go

help:
	@printf '%s\n' \
	  'migrate-up         Apply database migrations' \
	  'migrate-down       Roll back one migration' \
	  'migrate-version    Print current migration version' \
	  'test               Run unit tests (integration tests skip without TEST_DATABASE_URL)' \
	  'lint               gofmt check + go vet' \
	  'build              Build all Go packages' \
	  'run-api            Start the API server' \
	  'run-worker         Start the worker' \
	  'run-gateway        Start the P5 gateway runtime daemon' \
	  'web-build          Build the web UI' \
	  'web-lint           Lint the web UI' \
	  'web-test           Run web utility tests' \
	  'ci                 Go + web lint/test/build (matches GitHub CI scope)' \
	  'ci-go              Go-only lint + test + build'

migrate-up:
	go run ./cmd/migrate -direction up

migrate-down:
	go run ./cmd/migrate -direction down -steps 1

migrate-version:
	go run ./cmd/migrate -direction version

test:
	go test ./...

lint:
	@files="$$($(GOFMT) -l .)"; if [ -n "$$files" ]; then echo "gofmt needed:"; echo "$$files"; exit 1; fi
	go vet ./...

build:
	go build ./...

run-api:
	go run ./cmd/api

run-worker:
	go run ./cmd/worker

run-gateway:
	go run ./cmd/gateway

web-build:
	cd web && npm run build

web-lint:
	cd web && npm run lint

web-test:
	cd web && npm test

ci-go: lint test build

ci: lint test build web-lint web-test web-build
