.PHONY: build run migrate-up migrate-down migrate-status migrate-create test test-race sqlc-gen sqlc-check lint docker-up docker-down web-copy

MODULE  := github.com/Ssnakerss/E-Wardrobe
SERVER  := ./cmd/server
CLI     := ./cmd/wardrobe
# Migrations live next to the Go package that embeds them (see
# internal/platform/migration/migration.go, //go:embed migrations/*.sql).
# The old value (../../migrations) pointed at a directory that does not exist.
MIGRATIONS := ./internal/platform/migration/migrations

# NOTE: the goose CLI package (github.com/pressly/goose/v3/cmd/goose) imports
# every database driver goose supports, and those modules are not in go.sum,
# so `go run ...cmd/goose` currently fails with "missing go.sum entry".
# The server applies migrations on startup, so these targets are only needed
# for manual status/rollback work; wiring the CLI as a pinned Go tool
# (go.mod `tool` directive) is tracked as a follow-up.
GOOSE     := go run github.com/pressly/goose/v3/cmd/goose -dir $(MIGRATIONS)
GOOSE_ENV := GOOSE_DRIVER=postgres GOOSE_DBSTRING="$(DATABASE_URL)"

web-copy:
	cd ../web && npm run build
	rm -rf internal/webui/dist/*
	cp -r ../web/dist/* internal/webui/dist/

build: web-copy
	go build -o bin/server $(SERVER)
	go build -o bin/wardrobe $(CLI)

run:
	go run $(SERVER)

migrate-up:
	@test -n "$(DATABASE_URL)" || { echo "DATABASE_URL is not set"; exit 1; }
	$(GOOSE_ENV) $(GOOSE) up

migrate-down:
	@test -n "$(DATABASE_URL)" || { echo "DATABASE_URL is not set"; exit 1; }
	$(GOOSE_ENV) $(GOOSE) down

migrate-status:
	@test -n "$(DATABASE_URL)" || { echo "DATABASE_URL is not set"; exit 1; }
	$(GOOSE_ENV) $(GOOSE) status

migrate-create:
	@test -n "$(NAME)" || { echo "usage: make migrate-create NAME=my_change"; exit 1; }
	$(GOOSE) create $(NAME) sql

test:
	go test -race -count=1 ./...

test-race:
	go test -race -count=1 -run TestRace ./...

# sqlc is pinned by hand rather than by a go.mod `tool` directive: v1.29.0 is
# the version whose output is committed under internal/platform/database/sqlc.
# Install it with CGO_ENABLED=0, because pg_query_go otherwise links
# libpg_query through cgo and fails on the MinGW toolchain (undefined
# reference to __stack_chk_fail). A `tool` directive would pull sqlc's own
# dependency graph (grpc, cel-go, wazero) into go.mod and bump pgx along the
# way, which is not worth the review noise in a change that only regenerates
# query code.
SQLC      := sqlc
SQLC_WANT := v1.29.0

sqlc-gen: sqlc-check
	$(SQLC) generate

sqlc-check:
	@test -n "$(SQLC_WANT)" || { echo "SQLC_WANT is not set"; exit 1; }
	@$(SQLC) version | grep -q "$(SQLC_WANT)" || { echo "sqlc $(SQLC_WANT) required; install with: CGO_ENABLED=0 go install github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_WANT)"; exit 1; }

lint:
	golangci-lint run ./...

docker-up:
	docker compose -f ../deploy/docker-compose.dev.yaml up -d

docker-down:
	docker compose -f ../deploy/docker-compose.dev.yaml down
