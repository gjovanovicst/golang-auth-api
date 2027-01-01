# v2.1 Federation Security Matrix

Offline verification map for the OIDC/SAML federation, SSO policy, SCIM and
owner-managed admin membership work in the v2.1 milestone. Every test below runs without a
real IdP; OIDC uses an in-process RSA IdP and SAML uses an in-process signed IdP and
assertion/response producer. The CI job additionally runs `gosec`, `govulncheck`, the
full Go test suite, SDK checks and the docs linkcheck. The SAML IdP, admin GUI SSO, step-up and HA
state of v2.6 are covered by the
[Enterprise Identity Security Matrix](ENTERPRISE_IDENTITY_SECURITY_MATRIX.md).

## SSO login and identity

| Scenario | OIDC | SAML | Evidence |
|---|---|---|---|
| Valid login, state, nonce, PKCE, signed token/response, browser binding | ✓ | ✓ | `TestOIDCLoginStartAndCallback`, `TestSAMLStartAndACSCallback` |
| JIT provisioning, existing identity link, verified-domain gate | ✓ | ✓ (shared resolver) | `TestResolveIdentityJITAndLinking` |
| Replay of state/transaction | ✓ | ✓ | OIDC callback replay in `TestOIDCLoginStartAndCallback`; SAML state replay in `TestSAMLStartAndACSCallback`; assertion replay in `TestSAMLAssertionReplayCacheRejectsReuse` |
| Wrong browser / state-cookie binding | ✓ | ✓ | `TestOIDCLoginRejectsWrongBrowserNonce`, `TestSAMLSecurityMatrixRejectsTampering/wrong_browser_nonce` |
| Expired state/transaction | ✓ | ✓ | `TestOIDCExpiredStateAndWrongOrganization/expired_state`, `TestSAMLSecurityMatrixRejectsTampering/expired_state` |
| Tampered token/assertion or signature | ✓ | ✓ | `TestOIDCSecurityMatrixRejectsTampering/tampered_id_token_signature`, `TestSAMLSecurityMatrixRejectsTampering/tampered_signed_response` |
| Wrong audience / issuer | ✓ | ✓ (issuer/destination/signature via the vetted SAML library) | `TestOIDCSecurityMatrixRejectsTampering/wrong_audience`, `wrong_issuer`; SAML signature/issuer checks are enforced by `crewjam/saml` and covered by the tampered-response test |
| Wrong nonce | ✓ | n/a (`InResponseTo`/request ID) | `TestOIDCSecurityMatrixRejectsTampering/wrong_nonce`; SAML response binding in `TestSAMLStartAndACSCallback` |
| Wrong organization/provider | ✓ | ✓ | `TestOIDCExpiredStateAndWrongOrganization/provider_transaction_tampered_to_another_organization`, `TestSAMLSecurityMatrixRejectsTampering/wrong_provider` |
| Provider outage / unavailable provider | ✓ | ✓ | `TestOIDCProviderOutageFailsStart`; `TestSAMLSecurityMatrixRejectsTampering/provider_disabled`; discovery/JWKS and metadata parsing tests |
| Domain conflict / unverified provider | shared | shared | `TestDomainClaimAndVerification`, `TestOIDCProviderRejectsUnverifiedDomainAndIssuerMismatch`, `TestSAMLMetadataRejectsBadInput` |

## Policy, break-glass and administration

| Control | Evidence / operator check |
|---|---|
| Org/app `required` policy and per-domain activation | `TestSSOPolicyEnforcementAndLockoutGuards`; runbook policy checks |
| Local password blocked only when policy is active | `TestLoginBlocksPasswordWhenSSORequired`, `TestLoginFailsClosedWhenSSOPolicyErrors` |
| Break-glass admin GUI local login independent of SSO policy | Separate `GUIAuthMiddleware`/local admin login path; do not route admin GUI login through the app password handler. Policy can be relaxed/deleted via `TestSSOPolicyEnforcementAndLockoutGuards` and the admin GUI/API. See [operations runbook](../user/deploy/32-federation-operations-runbook.md). |
| Owner-managed admin membership, last-owner, privilege escalation, org isolation | `TestOwnerManagedOrganizationAdminMembershipAPI`, `TestAdminScopeMiddleware`, `TestAdminMutationMiddlewareAuditsEachArea`, `TestCSRFMiddlewareProtectsAdminMembershipGUI` |
| Secrets write-only + encryption at rest | `TestOIDCProviderCreationEncryptsSecretAndTestsDiscovery`, `TestUpdateKeepsStoredSecretWhenEmpty`, `TestReencryptOIDCProviderSecrets`; admin responses expose only `client_secret_stored`; GUI never renders the secret |

## SCIM completion

| Control | Evidence |
|---|---|
| `.search`, `id` filters, `If-Match`/`ETag`, explicit `501` for bulk/attribute selection | `internal/scim/scim_completion_test.go` |
| Cross-org isolation, token scope, duplicate/soft-deleted users and deprovisioning | `internal/scim/scim_db_test.go` |
| Group member removal revokes access only when no direct/other-team access remains | `scim_db_test.go` access-path assertions; PostgreSQL integration |

## Deliberate non-goals / residual limits

- SAML encrypted assertions, SP-signed AuthnRequests, single logout and IdP-initiated login
  are documented as unsupported in [SAML guide](../user/deploy/29-enterprise-sso-saml.md).
- IdP-asserted RBAC/entitlements are not accepted; SCIM Groups map to teams and team role
  grants stay admin-managed.
- SCIM bulk, `or` filters, attribute selection and password/2FA provisioning are not
  implemented; unsupported requests return explicit `400`/`501` SCIM errors.
- SSO policy applies to the local password login endpoint; passwordless/social methods and
  the local admin GUI authentication path are separate and documented in the
  [policy guide](../user/deploy/30-enterprise-sso-policy.md).
- A provider outage cannot be detected by the API for an already-started SAML redirect;
  operators use the runbook's break-glass and provider-disable steps.

## Verification commands

```bash
go test ./... -count=1
go test ./... -tags e2e -count=1          # with E2E_BASE_URL / running API
gosec -conf .gosec.json -exclude-dir=tmp -exclude-dir=site ./...
govulncheck ./...
make sdk-check
make ts-check
python scripts/build_user_docs.py && python tmp/linkcheck.py
```

Release-specific test names are kept stable so this matrix can be audited against the
milestone's CI logs. See the [v2.1.0 release notes](../releases/v2.1.0.md).
