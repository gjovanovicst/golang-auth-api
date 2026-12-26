# Admin AI Assistant

The admin AI assistant is an admin-only feature in the web GUI. Provider configuration is
deployment-wide and editable by **super-admins** on **Settings → AI Provider** (`/gui/ai`);
the chat panel and read/write tools built on this configuration are documented in the
follow-up sections of this page as they are enabled.

## Provider configuration (#90)

The AI page stores a single deployment-wide configuration row (`ai_settings`):

| Field | Meaning |
|---|---|
| Enabled | Master switch. The assistant stays unusable until the provider, model and required key are configured. |
| Provider | `openai-compatible` or `anthropic`. |
| Base URL | Provider endpoint prefix. Empty uses the provider default (`https://api.openai.com/v1` or `https://api.anthropic.com/v1`). |
| Model | Model id (for Azure OpenAI, the deployment name). |
| API key | Write-only. Encrypted at rest; never returned to the browser or written to logs. |
| API version | Azure OpenAI API version (the `openai-compatible` path becomes `/openai/deployments/{model}/chat/completions?api-version=...`) or an optional `anthropic-version` override. |
| Max output tokens | Per-request output cap (default 1024; max 32768). |
| Temperature | Default sampling temperature (0–2; default 0.2). |
| Timeout | Per-provider request timeout in seconds (default 60; max 600). |

Every successful save is audited through the existing `ADMIN_ACTION` mechanism (request
bodies are never included, so keys never enter the audit trail). **Test connection** performs
a minimal non-streaming request and reports model, latency, warning and any error; errors
are sanitized and never contain the configured key. Test-connection POSTs are excluded from
mutation audit entries.

### Provider setup

**OpenAI**

- Provider: `openai-compatible`
- Base URL: `https://api.openai.com/v1`
- Model: e.g. `gpt-4o-mini`
- API key: an OpenAI key (stored encrypted or set as `AI_API_KEY`)

**Azure OpenAI**

- Provider: `openai-compatible`
- Base URL: `https://<resource>.openai.azure.com`
- Model: the deployment name
- API version: e.g. `2024-10-21`
- API key: the Azure key (sent as `api-key`)

**Anthropic**

- Provider: `anthropic`
- Base URL: empty (defaults to `https://api.anthropic.com/v1`) or your gateway
- Model: e.g. `claude-3-5-haiku-latest`
- API key: an Anthropic key (sent as `x-api-key`); an API key is required

**Ollama (local, no key)**

- Provider: `openai-compatible`
- Base URL: `http://localhost:11434/v1`
- Model: e.g. `llama3.1`
- API key: empty is allowed because the endpoint is loopback/private

**LM Studio (local, no key)**

- Provider: `openai-compatible`
- Base URL: `http://localhost:1234/v1`
- Model: the model id shown in LM Studio
- API key: empty is allowed for loopback/private endpoints

Public base URLs must use `https`. Plain `http` is allowed only for loopback or private
hosts and the AI page displays a warning; URLs with embedded credentials are rejected.
Redirects to a different host are refused. The URL is operator-controlled, so the SSRF
surface is the same as any operator-configured outbound integration; restrict who can be a
super-admin.

### Environment precedence

Environment variables override stored settings (and the AI page shows an “env override”
badge):

| Variable | Overrides |
|---|---|
| `AI_ENABLED` | Enabled toggle (`true`/`false`) |
| `AI_PROVIDER` | Provider |
| `AI_BASE_URL` | Base URL |
| `AI_MODEL` | Model |
| `AI_API_KEY` | API key (shown as “from environment”; never echoed) |
| `AI_API_VERSION` | API version |
| `AI_MAX_OUTPUT_TOKENS` | Max output tokens |
| `AI_TEMPERATURE` | Temperature |
| `AI_TIMEOUT_SECONDS` | Timeout |

`AI_API_KEY` is read from the environment only at runtime and is never written to the
database. If no environment key is set, the encrypted DB key is used.

### API key storage and rotation

- Stored keys are AES-256-GCM ciphertext encrypted with the existing webhook secret keyring
  (`WEBHOOK_SECRET_ENCRYPTION_KEY`, key version stored on the row). The plaintext key is
  never returned in HTML/JSON, never logged, and never included in `ADMIN_ACTION` details.
- Saving with an empty API key field **keeps** the stored key. Tick **Remove the stored
  encrypted key** to clear it.
- To replace a key, enter a new value and save. To rotate the encryption keyring, follow the
  [webhook keyring rotation runbook](26-runbook.md): set the new current key/version and keep
  the previous key with its version until AI settings and other encrypted rows have been
  re-saved or re-encrypted. If the old key is removed while a stored AI key still references
  that version, the page reports that the stored key cannot be decrypted and the assistant
  stays unavailable; re-enter the provider key to write it with the current keyring version.
- If `WEBHOOK_SECRET_ENCRYPTION_KEY` is not configured, saving a provider key is rejected
  (a local Ollama/LM Studio endpoint without a key can still be configured).

### Disabled / unconfigured behaviour

The assistant is unavailable until the enabled toggle is on and the provider, model and
required key are usable. The AI page shows the exact safe reason (missing provider/model/key,
invalid URL, disabled toggle, undecryptable stored key) and the effective source for env
overrides. Disabling the master switch (or setting `AI_ENABLED=false`) keeps the admin GUI
fully usable and makes the assistant unavailable; it does not affect user authentication.

### Data egress notice

When the assistant is enabled, prompts, page context, read-tool results and documentation
snippets will be sent to the configured provider (chat/tools follow in the assistant
rollout). A hosted provider receives that data outside this host; a local provider
(Ollama/LM Studio on loopback/private network) keeps it on the host. The provider settings
page displays this notice and the key status at all times. Secrets (provider keys, user
password hashes, TOTP secrets, recovery codes, API-key material, SMTP/DSN/ingestion/OIDC/
webhook secrets) are excluded from assistant prompts and tool output by the safety controls
that accompany the chat/tool rollout.

### Current scope

This page currently documents the provider settings page and adapters. The assistant chat
panel, read-only tools, confirmed write actions and their privacy/audit guarantees are
delivered in #91–#96 and will extend this guide; the tool catalog and incident runbook will
be published with those changes.
