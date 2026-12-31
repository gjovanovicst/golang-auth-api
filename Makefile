# Auth API Makefile

.PHONY: build run dev test check check-full e2e contract-fixture sdk-contract sdk-check sdk-parity ts-check python-sdk-check reencrypt-webhooks reencrypt-sso reencrypt-ai coverage coverage-check fmt fmt-check vet clean air setup-admin docs-site site-serve restore-drill migration-inventory

# Python interpreter used to build the documentation site.
# Windows: `make docs-site PYTHON=python`
PYTHON ?= python3

# Go toolchain and the directories that hold hand-written code.
GO ?= go
GO_DIRS ?= cmd internal pkg scripts sdk

# Flags for `make test`. CI overrides them to add the race detector and coverage.
TEST_FLAGS ?= -v

# swag version, pinned to the one in go.mod so generated docs are reproducible.
SWAG_VERSION ?= v1.16.4

# Build the application
build:
	go build -o bin/api.exe ./cmd/api

# Run the application without hot reload
run:
	go run ./cmd/api

# Run with hot reload using Air
dev:
	air

# Run tests
test:
	$(GO) test $(TEST_FLAGS) ./...

# Fail when any hand-written file is not gofmt-clean
fmt-check:
	@out="$$(gofmt -l $(GO_DIRS))"; \
	if [ -n "$$out" ]; then \
		echo "❌ gofmt needed for:"; \
		echo "$$out"; \
		echo "Run 'make fmt' and commit the result."; \
		exit 1; \
	fi
	@echo "✅ gofmt clean"

# Static checks that need no services (vet is part of the build)
vet:
	$(GO) vet ./...
	@echo "✅ go vet clean"

# Pre-PR gate: formatting, vet and the test suite.
# Local use: `make check`. In CI: `make check TEST_FLAGS="-v -race -coverprofile=coverage.out"`.
check: fmt-check vet test
	@echo "✅ make check passed (gofmt, vet, tests)"

# Full gate for a release: adds the linter and the security scanners,
# which need `make install-security-tools` and network access.
check-full: check lint security
	@echo "✅ make check-full passed (lint + security included)"

# End-to-end smoke test against a running API (register → 2FA → refresh → logout).
# Expects the base URL from BASE_URL (default http://localhost:8080) and the same
# PostgreSQL/Redis the API uses; `make docker-dev` provides both.
e2e:
	$(GO) test -tags e2e ./test/e2e -v -count=1

# Seed the shared SDK live-contract fixture (needs the running API, PostgreSQL and Redis).
contract-fixture:
	CONTRACT_FIXTURE=1 $(GO) test -tags e2e ./test/e2e -run '^TestContractFixture$$' -v -count=1

# Run the Go/TS/Python live contract suites and backend-only admin/SCIM contracts after contract-fixture.
sdk-contract:
	cd sdk/go && $(GO) test -tags contract ./contract -v -count=1
	cd sdk/go && $(GO) test -tags contract ./authadmin -v -count=1
	cd sdk/go && $(GO) test -tags contract ./authadmin/scim -v -count=1
	cd sdk/ts && npm run build && npm run test:contract
	cd sdk/python && $(PYTHON) -m pytest -q tests/test_contract.py

# Vet and test the Go SDK (it lives in its own module under sdk/go)
sdk-check:
	cd sdk/go && $(GO) vet ./... && $(GO) test ./... -count=1

# Verify the Go/TS SDK method map against the shared parity manifest.
sdk-parity:
	$(PYTHON) scripts/check_sdk_parity.py

# Re-encrypt webhook secrets after a key rotation (see docs/user/deploy/26-runbook.md)
reencrypt-webhooks:
	$(GO) run ./cmd/reencrypt-webhooks

# Re-encrypt OIDC provider client secrets after a keyring rotation
reencrypt-sso:
	$(GO) run ./cmd/reencrypt-sso

# Re-encrypt deployment and organisation AI provider keys after a keyring rotation
reencrypt-ai:
	$(GO) run ./cmd/reencrypt-ai

# Typecheck, build and test the TypeScript SDK (install once: cd sdk/ts && npm ci)
ts-check:
	cd sdk/ts && npm run check

# Run the Python SDK unit tests (install once: pip install -e "./sdk/python[dev]")
python-sdk-check:
	cd sdk/python && $(PYTHON) -m pytest -q

# Coverage from a full test run (needs PostgreSQL and Redis: `make docker-dev` first)
coverage:
	$(GO) test -coverprofile=coverage.out ./...
	@$(GO) tool cover -func=coverage.out | tail -n 1

# Fail when statement coverage is below MIN_COVERAGE (default 4.0)
coverage-check:
	@sh scripts/check_coverage.sh coverage.out "$${MIN_COVERAGE:-4.0}"

# Create database backup
backup-db:
	@echo "Creating database backup..."
	@./scripts/backup_db.sh

# Restore a dump into a disposable scratch database and print drill evidence.
restore-drill:
	@if [ -z "$(DUMP)" ]; then echo "Usage: make restore-drill DUMP=backups/auth_db_....dump"; exit 1; fi
	@./scripts/restore_drill.sh "$(DUMP)"

# Static migration contract: every forward migration must have a rollback sibling.
migration-inventory:
	@go test ./internal/database -run TestEveryForwardMigrationHasRollback -count=1

# Run the TOTP test (requires TEST_TOTP_SECRET environment variable)
test-totp:
	@if [ -z "$$TEST_TOTP_SECRET" ]; then \
		echo "Error: TEST_TOTP_SECRET environment variable is required"; \
		echo "Set it with: export TEST_TOTP_SECRET=your_secret_here"; \
		echo "Or run: ./run_test_secret.sh"; \
		exit 1; \
	fi
	go run test_specific_secret.go

# Clean build artifacts and temporary files
clean:
	rm -rf bin/
	rm -rf tmp/
	go clean

# Install Air for hot reloading
install-air:
	go install github.com/air-verse/air@latest

# Setup development environment
setup: install-air
	go mod tidy
	go mod download

# Setup admin account for Admin GUI
setup-admin:
	go run ./cmd/setup

# Check code formatting
fmt:
	go fmt ./...

# Run linter (requires golangci-lint)
lint:
	golangci-lint run --timeout 5m

# Install security scanning tools
install-security-tools:
	@go install github.com/securego/gosec/v2/cmd/gosec@latest
	@go install github.com/sonatype-nexus-community/nancy@latest
	@go install golang.org/x/vuln/cmd/govulncheck@v1.11.0

# Run security scan with gosec
security-scan:
	@gosec -conf .gosec.json ./...

# Run vulnerability scan with nancy
vulnerability-scan:
	@go list -json -deps ./... | nancy sleuth

# Run Go vulnerability scan (source and binary)
govulncheck:
	@govulncheck ./...
	@go build -o bin/api ./cmd/api
	@govulncheck -mode=binary bin/api

# Run all security checks
security: security-scan vulnerability-scan govulncheck

# Build for production
build-prod:
	CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o bin/api ./cmd/api

# Docker commands

# Run development environment with Docker
docker-dev:
	./dev.sh

# Run production environment with Docker
docker-compose-build:
	docker-compose build

# Stop and remove containers, networks, images, and volumes	
docker-compose-down:
	docker-compose down

# Start Docker containers in detached mode with build
docker-compose-up:
	docker-compose up -d --build

# Docker build
docker-build:
	docker build -t auth-api .

# Docker run
docker-run:
	docker run -p 8080:8080 --env-file .env auth-api

# Generate documentation using Swagger (version pinned so output is reproducible)
swag-init:
	$(GO) run github.com/swaggo/swag/cmd/swag@$(SWAG_VERSION) init -g cmd/api/main.go -o docs

# Build the static documentation site (user guide + API reference)
docs-site:
	$(PYTHON) scripts/build_user_docs.py

# Build and preview the documentation site at http://localhost:4173
site-serve: docs-site
	cd site && $(PYTHON) -m http.server 4173

# Database Migration commands

# Show migration status
migrate-status:
	@echo "Running migration status check..."
	@docker exec -it auth_db psql -U postgres -d auth_db -c "\dt" || echo "Database not running. Start with: make docker-dev"

# Apply all pending migrations (Auto-discovery)
migrate-up:
	@chmod +x scripts/apply_pending_migrations.sh
	@./scripts/apply_pending_migrations.sh

# Rollback last migration (Auto-discovery)
migrate-down:
	@chmod +x scripts/rollback_last_migration.sh
	@./scripts/rollback_last_migration.sh

# List available migrations
migrate-list:
	@echo "Available migrations:"
	@ls -1 migrations/*.sql 2>/dev/null || echo "No migrations found"

# Create database backup (Docker-aware)
migrate-backup:
	@echo "Creating database backup..."
	@mkdir -p backups
	@docker exec auth_db pg_dump -U postgres auth_db > backups/backup_$(shell date +%Y%m%d_%H%M%S).sql
	@echo "✅ Backup created in backups/ directory"

# Test database connection (Docker-aware)
migrate-test:
	@echo "Testing database connection..."
	@docker exec auth_db psql -U postgres -d auth_db -c "SELECT version();" && echo "✅ Connection successful!" || echo "❌ Connection failed. Start with: make docker-dev"

# Check database tables and schema (Docker-aware)
migrate-check:
	@echo "Checking database schema..."
	@echo "\n📋 Tables:"
	@docker exec auth_db psql -U postgres -d auth_db -c "\dt"
	@echo "\n📊 Activity Logs Structure:"
	@docker exec auth_db psql -U postgres -d auth_db -c "\d activity_logs"

# Interactive migration tool (if you have psql locally)
migrate:
	@./scripts/migrate.sh

# Initialize migration tracking (first time only)
migrate-init:
	@echo "Initializing migration tracking..."
	@docker exec -i auth_db psql -U postgres -d auth_db < migrations/00_create_migrations_table.sql
	@echo "✅ Migration tracking initialized!"

# Check which migrations are tracked in database
migrate-status-tracked:
	@echo "📋 Migrations recorded in database:"
	@docker exec auth_db psql -U postgres -d auth_db -c "SELECT version, name, applied_at, execution_time_ms || 'ms' as duration FROM schema_migrations ORDER BY applied_at;" 2>/dev/null || echo "⚠️  Tracking not initialized. Run: make migrate-init"

# Mark migration as applied manually
migrate-mark-applied:
	@if [ -z "$(VERSION)" ] || [ -z "$(NAME)" ]; then \
		echo "Usage: make migrate-mark-applied VERSION=20240103_000000 NAME=\"description\""; \
		exit 1; \
	fi
	@docker exec auth_db psql -U postgres -d auth_db -c \
		"INSERT INTO schema_migrations (version, name, success) VALUES ('$(VERSION)', '$(NAME)', true) ON CONFLICT (version) DO NOTHING;"
	@echo "✅ Migration $(VERSION) marked as applied"

# Show help
help:
	@echo "Available commands:"
	@echo "  build                - Build the application"
	@echo "  run                  - Run the application"
	@echo "  dev                  - Run with hot reload (Air)"
	@echo "  test                 - Run tests (TEST_FLAGS=... to override flags)"
	@echo "  fmt-check            - Fail when a file is not gofmt-clean"
	@echo "  vet                  - Run go vet"
	@echo "  check                - Pre-PR gate: fmt-check, vet, tests"
	@echo "  check-full           - check + lint + security (needs the scanners installed)"
	@echo "  e2e                  - End-to-end smoke test against a running API (BASE_URL)"
	@echo "  sdk-check            - Vet and test the Go SDK (sdk/go module)"
	@echo "  ts-check             - Typecheck, build and test the TypeScript SDK"
	@echo "  coverage             - Run the suite with a coverage profile and print the total"
	@echo "  coverage-check       - Fail when coverage is below MIN_COVERAGE (default 4.0)"
	@echo "  test-totp            - Run TOTP test (requires TEST_TOTP_SECRET env var)"
	@echo "  clean                - Clean build artifacts"
	@echo "  install-air          - Install Air for hot reloading"
	@echo "  setup                - Setup development environment"
	@echo "  setup-admin          - Create admin account for Admin GUI"
	@echo "  fmt                  - Format code"
	@echo "  lint                 - Run linter"
	@echo "  install-security-tools - Install gosec and nancy security scanners"
	@echo "  security-scan        - Run gosec security scanner"
	@echo "  vulnerability-scan   - Run nancy vulnerability scanner"
	@echo "  security             - Run all security checks"
	@echo "  build-prod           - Build for production"
	@echo "  docker-dev           - Run development environment with Docker"
	@echo "  docker-compose-build - Build Docker images using docker-compose"
	@echo "  docker-compose-down  - Stop and remove Docker containers, networks, images, volumes"
	@echo "  docker-compose-up    - Start Docker containers in detached mode with build"
	@echo "  docker-build         - Build Docker image (auth-api)"
	@echo "  docker-run           - Run Docker container with environment from .env"
	@echo "  swag-init            - Generate Swagger documentation (docs/)"
	@echo ""
	@echo "Database Migration commands (Docker-compatible):"
	@echo "  migrate-status       - Show database tables"
	@echo "  migrate-up           - Apply pending migrations (Docker)"
	@echo "  migrate-down         - Rollback last migration (Docker)"
	@echo "  migrate-check        - Check database schema details"
	@echo "  migrate-backup       - Create database backup (Docker)"
	@echo "  migrate-test         - Test database connection (Docker)"
	@echo "  migrate-list         - List available migration files"
	@echo "  migrate              - Interactive tool (requires local psql)"
	@echo "  migration-inventory  - Verify every forward migration has a rollback sibling"
	@echo ""
	@echo "Recovery commands:"
	@echo "  restore-drill        - Restore DUMP into a disposable scratch database (DUMP=...)"
	@echo "  backup-db            - Create a database backup"
	@echo ""
	@echo "Migration Tracking (Advanced):"
	@echo "  migrate-init         - Initialize migration tracking table"
	@echo "  migrate-status-tracked - Show tracked migrations in database"
	@echo "  migrate-mark-applied - Mark migration as applied (VERSION=... NAME=...)"





