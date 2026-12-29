# SDK live contract fixtures

This directory holds the shared input for the Go, TypeScript and Python live contract
suites. `fixture.json` is generated and ignored by git; never commit it.

## Run locally

Start the API with PostgreSQL/Redis (`make docker-dev`), then:

```bash
make contract-fixture
make sdk-contract
```

`make contract-fixture` runs the tagged E2E helper `TestContractFixture`. It seeds the
default tenant/application/RBAC rows, registers a fresh user through the real API, marks
that fixture user's email verified in PostgreSQL, and writes:

```json
{
  "base_url": "http://localhost:8080",
  "app_id": "00000000-0000-0000-0000-000000000001",
  "email": "sdk-contract-…@example.com",
  "password": "Str0ng!Passw0rd",
  "webhook_secret": "whsec_test_secret",
  "webhook_payload": "{\"id\":\"evt_1\",\"type\":\"user.registered\"}",
  "webhook_signature": "sha256=aadea9440217331e89af319cd26879b445820d279577cff5965d77ca2ec14ab9"
}
```

Override the output path with `CONTRACT_FIXTURE_FILE`. All three suites read the same path
by default (`../../contract/fixture.json` relative to their package/test directory).

## Shared scenarios

All three language suites execute the same live Tier A/B checks:

- fixture login, profile read, profile update, refresh and logout semantics;
- session list, social accounts, trusted devices, backup-email status and phone status;
- activity-log list, event types and JSON export;
- wrong-password login mapped to HTTP 401 (Go `authapi.IsStatus`, TypeScript `ApiError.isStatus`, Python `ApiError.is_status`);
- webhook HMAC vector generated from the shared fixture.

No hosted IdP, SMTP server, admin key or browser is required. Each run registers a fresh
fixture user, so the live checks are safe to repeat and leave no shared state except that
user.

## CI

The `SDK Contract` workflow job starts PostgreSQL, Redis and the API, runs
`make contract-fixture`, then `make sdk-contract` (Go, TypeScript and Python). The normal
SDK unit suites stay network-free; this job is the live proof that the clients still match
the API.

The TypeScript contract test is intentionally outside `npm test`: run `npm run build`
followed by `npm run test:contract` after the fixture exists.

`make sdk-parity` (or `python3 scripts/check_sdk_parity.py`) reads `parity.json` and fails
when a mirrored Go/TS method, helper or documented Go-only helper disappears. The Python
client follows the same live scenarios; its method surface is tracked in the SDK guide and
parity matrix. The CI `SDK Contract` job runs the manifest check before the live suites.
