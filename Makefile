GO ?= go
BIN ?= pomelo-sim
SQLITE_PATH ?= pomelo-simulator.db
PROVIDER_URL ?= http://localhost:8081
ELIGIBLE_DATABASE_DSN ?=
ELIGIBLE_DATABASE_DRIVER ?= pgx

.PHONY: test lint check build run-http run-cli tidy

test:
	$(GO) test ./...

lint:
	$(GO) vet ./...

check: lint test

build:
	$(GO) build -o $(BIN) ./cmd/pomelo-sim

run-http:
	POMELO_PROVIDER_URL="$(PROVIDER_URL)" \
	POMELO_ELIGIBLE_DATABASE_DSN="$(ELIGIBLE_DATABASE_DSN)" \
	POMELO_ELIGIBLE_DATABASE_DRIVER="$(ELIGIBLE_DATABASE_DRIVER)" \
	$(GO) run ./cmd/pomelo-sim serve-http

run-cli:
	POMELO_PROVIDER_URL="$(PROVIDER_URL)" \
	POMELO_ELIGIBLE_DATABASE_DSN="$(ELIGIBLE_DATABASE_DSN)" \
	POMELO_ELIGIBLE_DATABASE_DRIVER="$(ELIGIBLE_DATABASE_DRIVER)" \
	$(GO) run ./cmd/pomelo-sim $(ARGS)

tidy:
	$(GO) mod tidy
