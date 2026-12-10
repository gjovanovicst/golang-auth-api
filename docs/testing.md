# Testing

---

## Running Tests

```bash
# All tests with verbose output
make test

# Specific package
go test -v ./internal/auth/...

# Specific test function
go test -v ./internal/user -run TestRegister

# No caching
go test -v ./internal/user -run TestRegister -count=1

# With race detector
go test -v -race ./internal/user

# With coverage report
go test -cover ./...

# 2FA TOTP test (requires TEST_TOTP_SECRET env var)
make test-totp
```

---

## Manual API Testing

```bash
# Using the test script
./test_api.sh

# Or use the interactive Swagger UI
# Navigate to: http://localhost:8080/swagger/index.html
```

---

## Test Coverage

`make coverage` runs the suite with a profile and prints the total; part of the suite
needs PostgreSQL and Redis, so start the dev stack first:

```bash
make docker-dev
make coverage          # writes coverage.out and prints the total
```

CI enforces an absolute floor in the `Test` job (`make coverage-check`, currently **4.0%** — measured 4.6% when the gate was added, so
CI noise has headroom; override with `MIN_COVERAGE`) and Codecov posts the project/patch status with
a one-point tolerance, so a PR cannot quietly lower coverage. Generated code
(`docs/docs.go`) and the e2e package are excluded from both.

```bash
make coverage-check                    # against the existing coverage.out
MIN_COVERAGE=10 make coverage-check    # when raising the floor
```

The floor is meant to move up as the suite grows: raise `MIN_COVERAGE` in
`.github/workflows/ci.yml` when the real total has comfortable headroom.

The project includes:

- Unit tests for core logic
- Integration tests for API endpoints
- 2FA/TOTP verification tests
- Authentication flow tests
- Database operation tests
- Rate limiter tests
- Security header tests
- DTO validation tests
- CSRF comparison tests
- Error type tests
- API key utility tests

---

## End-to-end smoke test

`make e2e` drives a running instance through the lifecycle a real client uses:
register → verify email → log in → enrol TOTP → log out → log in with the second
factor → rotate the refresh token → log out.

```bash
make docker-dev   # PostgreSQL on 5433, Redis on 6379, API on 8080
make e2e
```

The suite (`test/e2e`, build tag `e2e`) talks HTTP only and seeds an idempotent
fixture — tenant, application, permissions and the `member` role — so it also runs
against a fresh database. The verification token, which a user reads from their
inbox, is read from the same Redis key the API wrote, because no SMTP is configured.

Configuration comes from the environment, falling back to `../../.env` when present:

| Variable | Default | Purpose |
|---|---|---|
| `BASE_URL` | `http://localhost:8080` | API under test |
| `DB_HOST` / `DB_PORT` / `DB_USER` / `DB_PASSWORD` / `DB_NAME` | `localhost` / `5433` / `postgres` / `postgres` / `auth_db` | fixture + user lookup |
| `REDIS_ADDR` / `REDIS_PASSWORD` | `localhost:6379` / empty | verification token |
| `APP_ID` | `00000000-0000-0000-0000-000000000001` | application under test |

Each run registers one user (`e2e-<id>@example.com`); it is left in the database.
CI runs the same target in the `E2E Smoke` job against throwaway Postgres and Redis
service containers.

---

## Before Committing

```bash
make check            # Pre-PR gate: gofmt, go vet, tests
make check-full       # check + golangci-lint + security scans (tools required)
make swag-init        # Regenerate Swagger docs when handlers change
```

`make check` is what CI runs in the `Test` job, with `TEST_FLAGS` adding the race
detector and coverage (`make check TEST_FLAGS="-v -race -coverprofile=coverage.out"`).
Use `make fmt` to fix formatting failures reported by `fmt-check`.

---

## OpenAPI Drift

`docs/swagger.json`, `docs/swagger.yaml` and `docs/docs.go` are generated from the
handler annotations. The `OpenAPI Drift` CI job regenerates them with the pinned swag
version and fails when the working tree changes, so the published spec cannot silently
fall behind the code.

If it fails, run `make swag-init`, review the diff (a new route, a changed DTO, a
corrected annotation) and commit the regenerated files with the code change.


