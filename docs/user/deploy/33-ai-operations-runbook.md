# AI operations runbook

Operator runbook for v2.2 AI operations: deployment and organisation AI providers, budgets,
usage, key rotation, outages, diagnostics, incident handling and rollback. The assistant is
admin-only; see [Admin AI Assistant](27-admin-assistant.md) for the provider/tool reference
and [AI Operations Security Matrix](../features/AI_OPERATIONS_SECURITY_MATRIX.md) for the
test/control map.

## Access and roles

| Actor | Capability |
|---|---|
| Super-admin | Deployment provider `Settings → AI Provider` (`/gui/ai`); any organisation's AI Operations; all-org usage through the owner-level API |
| Organisation owner | Own organisation's provider/BYO settings, budgets and usage on **Security → AI Operations** (`/gui/ai-operations`) |
| Organisation admin | Uses the assistant and sees organisation usage/status read-only; cannot edit provider or budgets |
| Organisation-bound admin key | Owner-level API access for its own organisation (`organizations:read`/`organizations:write`) |

Organisation API: `GET/PUT /admin/organizations/{id}/ai-settings`,
`POST /admin/organizations/{id}/ai-settings/test`, `GET /admin/organizations/{id}/ai-usage`.
Cross-organisation targets return `404`. Provider keys are write-only and encrypted; audit
never contains request bodies. Test endpoints are excluded from mutation audit; saves and
budget changes are audited.

## Provider configuration

1. Configure the deployment default as a super-admin on `/gui/ai` (or via `AI_*` env); keep
   **Enable AI assistant** off until the provider/model/key is valid and **Test connection**
   succeeds.
2. An organisation owner can keep `mode=default` (fallback to deployment) or select
   `mode=byo` with its own provider/key/model. Test before enabling users/assistant traffic.
   A selected BYO row that is incomplete or invalid fails closed — it never silently sends
   data to the deployment provider.
3. `AI_ENABLED=false` (or the deployment enabled toggle off) is the global kill switch for
   every organisation. `AI_ALLOW_ORG_PROVIDER_CONFIG=false` locks organisations to the
   deployment provider: BYO saves are rejected and existing BYO rows fail closed while
   default mode continues. Restart is required for environment-variable changes.
4. Deployment env provider/key/model variables configure only the deployment default; they
   do not override an organisation's BYO row.
5. Changing from BYO to `mode=default` is explicit; disable the organisation/AI globally if a
   provider is compromised. Verify one assistant message and the status in the assistant
   panel after every provider change.

## Token budgets and usage

- Daily and monthly budgets are UTC periods; `0` means no additional cap. The organisation
  per-admin daily limit can only tighten the deployment `AI_DAILY_TOKEN_LIMIT`, not raise
  it. Set the **Per-admin daily limit** to `0` to inherit the deployment cap.
- Budgets are checked before every provider call. Reaching any limit emits a safe error and
  blocks further calls until the period resets. A call already in flight can finish and push
  usage over the cap once before its provider-reported usage is persisted; this is not a
  transactional billing guarantee.
- The warning threshold (default 80%) is shown in the assistant usage bar and AI Operations
  page; it does not block calls. Provider-reported usage is authoritative; if a provider
  omits usage, a conservative local estimate is charged and marked `estimated`.
- The **AI Operations** page shows the current UTC month total, daily/monthly budget state
  and breakdowns by admin, provider/model and UTC day. The API accepts inclusive
  `from`/`to` dates (default current month to today, max 366 days) and returns no prompts,
  responses or message content.
- To lower spend immediately, disable the organisation (`enabled=false`), set a lower
  budget/warning, or use the global kill switch. Disabling the assistant does not affect
  normal app login/token endpoints.

## Key rotation and provider-key incidents

- **Provider API key compromise:** disable the assistant/org AI, rotate the key at the
  provider, save the new key in the relevant provider form (or replace `AI_API_KEY`), run
  **Test connection**, then re-enable. Revoke the old provider key only after the test and a
  smoke message. Review `via=ai-assistant` audit entries; never post keys/tokens in tickets.
- **Keyring rotation:** follow the [webhook keyring runbook](26-runbook.md). While current +
  previous keys are configured, run:
  ```bash
  go run ./cmd/reencrypt-ai -dry-run
  make reencrypt-ai
  ```
  This migrates both `ai_settings` deployment keys and all `organization_ai_settings` BYO
  keys, verifies every round-trip and is idempotent. It must finish before removing the
  previous key. If the previous key is removed too early, stored keys cannot be decrypted;
  re-enter them to write current-version ciphertext. `reencrypt-sso` and
  `reencrypt-webhooks` remain separate scoped tools.
- **Corrupt/undecryptable key:** the assistant/org provider reports a safe unavailable
  reason; disable the org/AI, re-enter the provider key, test, and re-enable. Audit/logs must
  not contain the key.

## Provider outage and budget stop

1. Check the provider status/API key/quota and the safe error shown in the assistant or Test
   connection. A 429/5xx/timeout fails closed; no automatic failover or data transfer occurs.
2. If the deployment provider is down, set the affected org to `mode=byo` only if a healthy
   org provider/key exists, or leave it unavailable. No silent fallback from BYO is allowed.
3. For a budget stop, confirm the current UTC usage/budget on AI Operations or
   `GET /admin/organizations/{id}/ai-usage`, then raise the budget only through an audited
   owner/super-admin save or wait for the period reset. Do not bypass by changing keys.
4. If needed, disable the affected organisation (or global AI) so users receive the safe
   unavailable message while preserving the admin GUI and normal authentication.

## Diagnostics, incidents and rollback

- The admin assistant exposes read-only `get_sso_status`, `get_scim_status` and
  `get_ai_status` tools (org-scoped). They return only allowlisted summaries; never ask the
  assistant to reveal keys, tokens, SAML metadata, request bodies or message content.
- Failed SCIM API requests record a safe `SCIM_OPERATION_FAILED` activity entry (operation,
  status, SCIM type, actor) used by `get_scim_status`; payloads/tokens are not logged.
- Suspected provider/key or assistant compromise: set `AI_ENABLED=false`/disable the org,
  preserve logs and audit, follow [SECURITY.md](../../../SECURITY.md) private reporting, rotate
  keys after investigation, and re-enable only after Test connection and a smoke message.
- Rollback to the previous binary is supported with the additive v2.2 tables/columns left in
  place; org AI settings/budgets are ignored by the previous binary and deployment defaults
  resume. Remove `AI_ALLOW_ORG_PROVIDER_CONFIG` changes as appropriate. Do not drop the
  migration tables as an incident response; disable/migrate through the API/GUI first.
- There is no public/end-user AI chat in v2.2. Do not expose the admin assistant endpoints
  as a public chat surface; public chat requires a separate design and trust boundary.

## Verification checklist

- [ ] `/health` is healthy; `/gui/login` and admin GUI work for a local break-glass admin.
- [ ] Deployment and org providers pass **Test connection**; BYO/default mode is intentional.
- [ ] Budgets/warning are set; AI Operations shows current usage and no unexpected spend.
- [ ] The global kill switch and org disable path were tested in a maintenance window.
- [ ] `reencrypt-ai` dry run and apply are executed before any keyring `..._PREVIOUS` removal.
- [ ] Audit review finds only metadata (no keys, prompts, request bodies or content).
- [ ] Docs/matrix linkcheck and release checks pass; see [v2.2.0 release notes](../../releases/v2.2.0.md).
