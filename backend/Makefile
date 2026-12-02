# tekmaPayamak backend. No Docker: uses the local PostgreSQL (Homebrew).
# Create .env with `make env session=<name>` (per-session database and ports,
# see CLAUDE.md "Local dev"), then `make db migrate run-api`.

-include .env
export

GO ?= go

# Per-session isolation: "<database> <port prefix>". Every port a session
# uses is <prefix><offset> (offsets in .env.example), e.g. core 8080-8087.
SESSION_core         := tekma_core_dev 80
SESSION_messaging    := tekma_msg_dev 81
SESSION_pishgamrayan := tekma_pishgam_dev 82
SESSION_smpp         := tekma_smpp_dev 83
SESSION_integrator   := tekma_int_dev 84
SESSION_portal       := tekma_portal_dev 85

# Database name and a maintenance URL on the SAME server/user/options as
# DATABASE_URL (database "postgres", pgxpool-only pool_* params removed so
# psql accepts it). Both are empty when DATABASE_URL is not a postgres URL.
DB_URL_OK    := $(shell printf '%s' "$(DATABASE_URL)" | grep -Eq '^postgres(ql)?://' && echo 1)
DB_NAME      := $(if $(DB_URL_OK),$(shell printf '%s' "$(DATABASE_URL)" | sed -E 's|^[a-z]+://[^/?]*/?||; s|[?].*$$||'))
DB_ADMIN_URL := $(if $(DB_URL_OK),$(shell printf '%s' "$(DATABASE_URL)" | sed -E 's|^([a-z]+://[^/?]*)/?[^?]*|\1/postgres|; s/([?&])pool_[a-z_]+=[^&]*/\1/g; s/&&+/\&/g; s/[?]&/?/; s/[?&]$$//'))

# Simulators (never the real PishgamRayan API or a real SMSC). Extra flags:
#   make run-pishgamsim PISHGAMSIM_FLAGS='-credit 5000 -block-links'
#   make run-smscsim SMSCSIM_FLAGS='-dlr-intermediate -throttle 0.1'
# The SMSC simulator's HTTP control API (MO injection, disconnects) listens on
# SMSCSIM_CONTROL_ADDR: from .env, else your SMSCSIM_ADDR port + 1
# (<prefix>86); set it empty to turn the control API off.
PISHGAMSIM_FLAGS ?=
SMSCSIM_FLAGS ?=
SMSCSIM_CONTROL_ADDR ?= $(patsubst %85,%86,$(SMSCSIM_ADDR))

.PHONY: help env db migrate migrate-status run-api run-worker run-gateway run-pishgamsim run-smscsim build test test-integration vet fmt fmt-check gen new-migration check

help: ## list targets
	@grep -E '^[a-z-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-18s %s\n",$$1,$$2}'

env: ## create .env for your session: make env session=core|messaging|pishgamrayan|smpp|integrator|portal
	@if [ -f .env ]; then echo ".env exists (delete it to regenerate)"; exit 0; fi; \
	set -- $(SESSION_$(session)); \
	if [ $$# -ne 2 ]; then echo "usage: make env session=<core|messaging|pishgamrayan|smpp|integrator|portal>"; exit 1; fi; \
	key=$$($(GO) run ./cmd/api genkey) || exit 1; \
	sed -e "s#__GENERATED__#$$key#" -e "s#__DB__#$$1#g" -e "s#__PP__#$$2#g" .env.example > .env \
		&& echo "wrote .env for session $(session): database $$1, ports $${2}80-$${2}87"

db: ## create the database named in DATABASE_URL on DATABASE_URL's server (idempotent)
	@test -n "$(DB_URL_OK)" || { echo "DATABASE_URL must be a postgres:// URL; run 'make env session=<name>'"; exit 1; }
	@printf '%s' "$(DB_NAME)" | grep -Eq '^[a-z_][a-z0-9_]*$$' \
		|| { echo "DATABASE_URL names database '$(DB_NAME)'; use your session's lowercase name (CLAUDE.md, Local dev)"; exit 1; }
	@exists=$$(psql "$(DB_ADMIN_URL)" -X -v ON_ERROR_STOP=1 -Atc "SELECT 1 FROM pg_database WHERE datname = '$(DB_NAME)'") || exit 1; \
	if [ "$$exists" = 1 ]; then echo "database $(DB_NAME) exists"; \
	else psql "$(DB_ADMIN_URL)" -X -v ON_ERROR_STOP=1 -qc 'CREATE DATABASE "$(DB_NAME)"' && echo "created $(DB_NAME)"; fi

migrate: ## apply goose (out-of-order allowed) + River migrations
	$(GO) run ./cmd/api migrate

migrate-status: ## list goose migrations
	$(GO) run ./cmd/api migrate-status

run-api: ## run admin (ADMIN_ADDR) + public (PUBLIC_ADDR) + portal (PORTAL_ADDR) APIs
	$(GO) run ./cmd/api

run-worker: ## run background workers (River leader)
	$(GO) run ./cmd/worker

run-gateway: ## run the SMPP gateway (needs run-worker alongside: it is the River leader)
	$(GO) run ./cmd/smpp-gateway

run-pishgamsim: ## run the PishgamRayan simulator on PISHGAMSIM_ADDR (flags: PISHGAMSIM_FLAGS=...)
	@test -n "$(PISHGAMSIM_ADDR)" || { echo "PISHGAMSIM_ADDR is not set; run 'make env session=<name>'"; exit 1; }
	$(GO) run ./cmd/pishgamsim $(PISHGAMSIM_FLAGS)

run-smscsim: ## run the SMSC simulator on SMSCSIM_ADDR, control API on SMSCSIM_CONTROL_ADDR (flags: SMSCSIM_FLAGS=...)
	@test -n "$(SMSCSIM_ADDR)" || { echo "SMSCSIM_ADDR is not set; run 'make env session=<name>'"; exit 1; }
	$(GO) run ./cmd/smscsim -addr "$(SMSCSIM_ADDR)" -control "$(SMSCSIM_CONTROL_ADDR)" $(SMSCSIM_FLAGS)

build: ## build all binaries into ./bin
	$(GO) build -o bin/ ./cmd/...

test: ## unit tests only (TEST_DATABASE_URL is unset, so DB integration tests skip)
	env -u TEST_DATABASE_URL $(GO) test ./...

test-integration: ## all tests incl. Postgres integration (needs TEST_DATABASE_URL)
	@test -n "$(TEST_DATABASE_URL)" || { echo "set TEST_DATABASE_URL (e.g. postgres://localhost:5432/postgres?sslmode=disable)"; exit 1; }
	$(GO) test -count=1 ./...

vet: ## go vet
	$(GO) vet ./...

fmt: ## gofmt -w
	gofmt -w .

fmt-check: ## fail if any file needs gofmt
	@out=$$(gofmt -l .); test -z "$$out" || { echo "gofmt needed:"; echo "$$out"; exit 1; }

gen: ## run code generators (sqlc per module, oapi-codegen per config)
	@for f in $$(find internal -name sqlc.yaml); do echo "sqlc $$f"; (cd $$(dirname $$f) && $(GO) tool sqlc generate) || exit 1; done
	@for f in $$(find internal -name oapi-codegen.yaml); do echo "oapi-codegen $$f"; (cd $$(dirname $$f) && $(GO) generate ./...) || exit 1; done

new-migration: ## make new-migration name=<module>_<description> (module = dir under internal/)
	@test -n "$(name)" || { echo "usage: make new-migration name=<module>_<description>"; exit 1; }
	@f=migrations/$$(date -u +%Y%m%d%H%M%S)_$(name).sql; \
	printf -- '-- +goose Up\n\n-- +goose Down\n' > $$f && echo "created $$f"

check: fmt-check vet test ## what CI runs: gofmt, vet, unit tests (no database)
