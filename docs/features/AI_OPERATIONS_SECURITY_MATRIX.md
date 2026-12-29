# v2.2 AI Operations Security Matrix

Offline verification map for the v2.2 AI operations milestone: per-organisation provider
settings and resolution, budgets/usage, key rotation, owner/admin permissions and read-only
diagnostics. Every listed test runs without a hosted AI provider; provider calls use the
scripted offline harness and the database tests use temporary PostgreSQL databases.

## Provider settings and roles

| Control | Evidence |
|---|---|
| Default view for an organisation without a row (enabled, deployment default, no budgets) | `TestOrganizationSettingsDefaultView` |
| Owner settings save, write-only encrypted key, empty key preserves, explicit clear | `TestOrganizationSettingsSaveEncryptsAndPreservesKey` |
| Validation of mode/provider/base URL/budgets/threshold/tuning | `TestOrganizationSettingsValidation` |
| Owner-level `GET/PUT` settings and `POST .../test`; org-bound key own-org only; other org 404; no key in responses | `TestOrganizationAISettingsAPIOwnerScopeAndSecrets` |
| GUI: owner edit form, org-admin read-only, test endpoint, org-admin save forbidden | `TestAIOperationsPageOwnerAndAdminReadOnly`, `TestAIOperationsSaveForbidsOrgAdmin` |
| Additive migration and rollback leave existing AI/assistant data intact | `TestAIOperationsMigration` |

## Provider resolution and fallback

Resolution precedence: deployment `AI_ENABLED`/`ai_settings.enabled` global switch → org
`enabled=false` → BYO fail-closed → deployment default. Deployment env provider/key/model
overrides apply only to the deployment default; `AI_ALLOW_ORG_PROVIDER_CONFIG=false` locks
BYO.

| Scenario | Evidence |
|---|---|
| No org row uses deployment default | `TestOrganizationProviderResolutionMatrix` |
| BYO overrides deployment env and works when deployment default is unusable | `TestOrganizationProviderResolutionMatrix`, `TestAssistantUsesOrganisationProviderResolution` |
| Incomplete/invalid BYO fails closed (no silent fallback) | `TestOrganizationProviderResolutionMatrix` |
| Org disabled blocks fallback; deployment switch and `AI_ENABLED` are global kills | `TestOrganizationProviderResolutionMatrix`, `TestAssistantUsesOrganisationProviderResolution` |
| `AI_ALLOW_ORG_PROVIDER_CONFIG=false` blocks save and makes BYO rows fail closed without breaking default mode | `TestOrganizationProviderResolutionMatrix` |
| Provider test follows the same resolution; disabled/corrupt/incomplete paths fail safely | `TestOrganizationSettingsTestConnectionSafeErrors`, `TestOrganizationProviderResolutionMatrix` |

## Budgets, usage and enforcement

Daily/monthly periods are UTC; `0` means no additional org cap. The org per-admin daily
limit can only tighten the deployment cap. Budgets are checked before every provider call;
an in-flight call may overshoot once and further calls/turns are blocked.

| Control | Evidence |
|---|---|
| Org daily budget, warning threshold and per-admin tightening | `TestUsageAndOrganisationBudgetWarning`, `TestPerAdminOrgLimitOnlyTightens` |
| Budget stop before provider call (daily, monthly, per-admin) | `TestBudgetStopsBeforeProviderCall`, `TestBudgetWarningAllowsCallAndMonthlyBudgetStops` |
| Warning allows the call; missing provider usage is estimated and marked | `TestBudgetWarningAllowsCallAndMonthlyBudgetStops`, `TestMissingProviderUsageIsEstimatedAndPersisted` |
| Provider/model/source metadata and content-free PostgreSQL usage aggregation | `TestAssistantUsageReportPostgres` |
| Owner usage API scope, date bounds, totals/breakdown mapping and budget status | `TestOrganizationAIUsageAPIScopeAndReport` |
| Org usage GUI, owner/admin read-only behavior and secret-free rendering | `TestAIOperationsPageOwnerAndAdminReadOnly` |
| Existing per-admin cap/usage compatibility | `TestUsageSummaryAndDailyTokenLimit`, `TestStreamMessageTextAndUsage` |

## Key rotation

| Control | Evidence |
|---|---|
| Deployment `ai_settings` and every org BYO key migrate together | `TestReencryptAISecretsDeploymentAndOrganisations` |
| Base64 decode, decrypt, re-encrypt, round-trip verify, dry run and idempotency | `TestReencryptAISecretsDeploymentAndOrganisations` |
| Unknown key version, corrupt ciphertext and missing keyring fail safely | `TestReencryptAISecretsDeploymentAndOrganisations` |
| Operator commands: `reencrypt-ai` (AI keys), `reencrypt-sso` (SSO), `reencrypt-webhooks` (webhooks) | [AI operations runbook](../user/deploy/33-ai-operations-runbook.md) |

## Safe diagnostics and public surface

| Control | Evidence |
|---|---|
| New `get_sso_status`, `get_scim_status`, `get_ai_status` definitions registered and schema-valid | `TestRegistryDefinitionsAreStableAndValid` |
| Tool outputs omit provider keys/secrets/tokens, token hashes, SAML metadata/certs, verification tokens and request bodies; org scoped | `TestSSOSCIMAndAIStatusToolsAreSafeAndOrgScoped` |
| SCIM API failures record only operation/status/SCIM type/actor as `SCIM_OPERATION_FAILED`, never bodies/tokens | `internal/scim` error handler + `get_scim_status` failure mapping |
| Existing read/write tool safety, confirmation and redaction tests | `internal/aitools`, `internal/assistant/actions_test.go`, `safety_test.go` |
| Public/end-user chat is not shipped | No public `/assistant` route group; assistant routes are under `guiAuth`; public chat remains a deferred design decision |

## Deliberate limits / non-goals

- No public/end-user chat, public token issuance or end-user conversation model in v2.2.
- Token budgets only (no currency/cost budgets); provider pricing is deployment-specific.
- No automatic provider failover; BYO fails closed and default mode uses deployment settings.
- No new AI write tools and no AI access to provider/SMTP/OIDC/webhook/admin secrets.
- Usage reports contain token counts and labels only, never prompts, responses, tool results
  or message bodies.
- SCIM failures are summarized, not reproduced with request payloads (which may contain PII).

## Verification commands

```bash
go test ./... -count=1
gosec -conf .gosec.json -exclude-dir=tmp -exclude-dir=site ./...
govulncheck ./...
make sdk-check
make ts-check
python scripts/build_user_docs.py && python tmp/linkcheck.py
go run ./cmd/reencrypt-ai -dry-run
```

Release notes: [v2.2.0](../releases/v2.2.0.md).
