# CityRace monorepo task runner. `make help` lists targets.
# Component targets are stubs until their Phase 1 PRs land; each PR fills in its own block.

SHELL := /bin/bash
REDOCLY := npx -y @redocly/cli@1.34.5

# Load .env (if present) so Go targets see DATABASE_URL, TEST_DATABASE_URL, S3_*...
-include .env
export

.PHONY: help
help: ## Show targets
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-22s\033[0m %s\n", $$1, $$2}'

# ---------------------------------------------------------------- local infra
.PHONY: up down reset
up: ## Start Postgres/PostGIS + MinIO (and create buckets)
	docker compose up -d
	@echo "Postgres: localhost:5432  MinIO S3: localhost:9000  MinIO console: http://localhost:9001"

down: ## Stop local infra (keeps data)
	docker compose down

reset: ## Stop local infra and DELETE local volumes
	docker compose down -v

# ---------------------------------------------------------------- contracts
.PHONY: contracts lint-contracts validate-contracts
contracts: lint-contracts validate-contracts ## Lint + validate every contract (run before any PR touching /contracts)

lint-contracts: ## Lint OpenAPI with Redocly
	$(REDOCLY) lint

validate-contracts: ## Validate JSON Schemas, seed maps, realtime examples and negative fixtures
	python3 scripts/validate_contracts.py

# ---------------------------------------------------------------- components (filled in by Phase 1 PRs)
.PHONY: backend-test backend-lint backend-run seed codegen dev-keys web-dev web-test web-e2e ios-test android-test test
backend-test: ## go vet + go test incl. Postgres integration tests (needs `make up` and .env)
	cd backend && go vet ./... && go test -race -count=1 -p 1 ./...

backend-lint: ## golangci-lint
	cd backend && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...

codegen: ## Regenerate Go code: ogen server from contracts/api.yaml + sqlc queries
	cd backend && go tool sqlc generate && go generate ./internal/api ./internal/mapdef
	@if [ -d web-admin/node_modules ]; then cd web-admin && npm run gen:api; else echo "skip web-admin types (run npm ci in web-admin)"; fi

dev-keys: ## Create a local Ed25519 JWT signing key at backend/.dev/jwt_ed25519.pem
	mkdir -p backend/.dev && test -f backend/.dev/jwt_ed25519.pem || openssl genpkey -algorithm ed25519 -out backend/.dev/jwt_ed25519.pem

backend-run: ## Run API on :8080
	cd backend && go run ./cmd/api

seed: ## Publish docs/seed-maps into the local database (idempotent)
	cd backend && go run ./cmd/seed

web-dev: ## Web admin on :5173 (proxies the API on :8080)
	cd web-admin && npm install && npm run dev

web-test: ## Typecheck, lint, unit tests for web-admin
	@test -f web-admin/package.json || { echo "web-admin not scaffolded yet (PR W1)"; exit 0; }
	cd web-admin && npm ci && npm run typecheck && npm run lint && npm test -- --run

web-e2e: ## Web admin authoring test in a browser (E2E_API=real uses the API on :8080)
	cd web-admin && npm ci && npx playwright install chromium && npm run e2e

ios-test: ## Unit tests on iOS simulator (macOS only)
	@test -d ios/CityRace.xcodeproj || { echo "ios not scaffolded yet (PR I1)"; exit 0; }
	xcodebuild test -project ios/CityRace.xcodeproj -scheme CityRace -destination 'platform=iOS Simulator,name=iPhone 16' -quiet

android-test: ## Unit tests + lint for Android
	@test -f android/settings.gradle.kts || { echo "android not scaffolded yet (PR A1)"; exit 0; }
	cd android && ./gradlew testDebugUnitTest lintDebug ktlintCheck

test: contracts backend-test web-test ## Everything runnable on Linux CI
