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
