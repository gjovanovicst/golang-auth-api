# v2.6 Enterprise Identity Security Matrix

Verification map for the v2.6 milestone: the SAML IdP for applications, admin GUI SSO with
organisation IdPs, SSO branding, step-up authentication and shared SSO state. Every test runs
against an in-process service provider or a fake IdP; no hosted IdP is needed. Upstream OIDC/SAML
login for application users and inbound SCIM stay covered by the
[v2.1 Federation Security Matrix](FEDERATION_SECURITY_MATRIX.md).

Tests without a path are Go tests in `internal/`; **E2E** marks tests in `test/e2e` that CI runs
against a started API with PostgreSQL and Redis.

## SAML IdP for applications

| Scenario | Expected result | Evidence |
|---|---|---|
| Valid SP-initiated SSO | Signed assertion for the registered SP | `TestSAMLSPInitiatedSSOCompletesAndValidates`; **E2E** `TestSAMLIdPSPInitiatedSSOEndToEnd` |
| Valid SP-initiated logout | Signed `LogoutResponse` | `TestSAMLSPInitiatedSLOAndReplayRejection` |
| Unknown SP, wrong ACS URL, disabled SP | `400`, no assertion | `TestSAMLSSORejectsUnknownWrongACSAndDisabledSP` |
| SP or IdP disabled while the user signs in | `400`, no assertion | `TestSAMLLoginStopsWhenConfigurationIsDisabledMidFlow` |
| Old or future AuthnRequest | `400` | `TestSAMLSSORejectsStaleAuthnRequest` |
| Wrong audience, recipient, `InResponseTo`, or time window | A conforming SP rejects the assertion | `TestSAMLAssertionRejectsWrongAudienceRecipientRequestAndClock` |
| Replay of the login transaction, AuthnRequest or LogoutRequest | `400` on every instance | `TestSAMLIdPLoginSurvivesOutageAndIsSingleUseAcrossInstances`, `TestSAMLIdPSignedRequestReplayIsRejectedByAnotherInstance` |
| Unsigned LogoutRequest, wrong key, disabled SP | `400` | `TestSAMLSLORejectsUntrustedRequests` |
| SP of another application | `400` | `TestSAMLServiceProviderIsNotKnownToAnotherApplication` |
| Token of another application, inactive or unverified user | `401`/`403` with a generic message | `TestSAMLCompleteRejectsIneligibleUsersAndCrossApplication` |
| Admin API key of another organisation | Refused | `TestAdminSAMLIdPAPIOrgScope` |
| Signing-key rotation | Both certificates during the overlap; the retired key is rejected after it | `TestSAMLKeyRotationOverlapAndRetiredKeyRejection`, `TestMetadataLifecycleAndRotationOverlap` |
| Encryption-key rotation | The same signing key works without the old encryption key | `TestReencryptSigningKeysKeepsIdPUsableWithoutOldKey`, `TestReencryptSigningKeysDoesNotOverwriteConcurrentRotation` |
| No encryption key | The IdP cannot be enabled; no plaintext key is stored | `TestSigningKeyRequiresEncryption` |
| Unsafe SP metadata (DTD, size, bad certificate or URL) | Refused | `TestServiceProviderMetadataValidation` |

## Admin GUI SSO

| Scenario | Expected result | Evidence |
|---|---|---|
| Valid OIDC and SAML link and login | Normal admin session | **E2E** `TestAdminSSOWithOrganisationOIDC`, `TestAdminSSOWithOrganisationSAML`; `TestAdminSSOFullOIDCFlow` |
| Identity without a link, even with a matching email | Generic error; no admin or link is created | **E2E** `TestAdminSSOWithOrganisationOIDC`; `TestAdminSSOLinkAndLoginLifecycle` |
| Local 2FA enabled | No session until local 2FA is complete | **E2E** `TestAdminSSOWithOrganisationOIDC`; `TestAdminSSOLoginRequiresLocal2FAAndCompletes` |
| Disabled or removed provider, disabled or removed link | Generic error, no session | `TestAdminSSOLoginRejectsDisabledAndRemovedProvider`, `TestAdminSSOLinkAndLoginLifecycle` |
| Admin without membership in the provider's organisation | Login and link are refused | `TestAdminSSOLinkAndLoginLifecycle` |
| Unverified domain | Provider is not offered | `TestAdminSSODiscoveryUsesVerifiedDomain` |
| Replayed callback, callback in another browser | Generic error, no session | **E2E** `TestAdminSSOWithOrganisationOIDC`; `TestAdminOIDCCallbackRejectsDisabledProviderAndWrongNonce` |
| Replayed SAML response, response for another request | Generic error, no session | **E2E** `TestAdminSSOWithOrganisationSAML` |
| Wrong ID-token audience, issuer, nonce or signature | Refused | **E2E** `TestAdminSSOWithOrganisationOIDC` (audience); `TestOIDCSecurityMatrixRejectsTampering` |
| Signed assertion with the wrong audience, recipient, issuer, request or time window | Refused | `TestSAMLRejectsSignedAssertionWithWrongBinding` |
| Break-glass | Local login works while the provider is disabled | **E2E** `TestAdminSSOWithOrganisationOIDC` |
| Repeated attempts | Rate-limited | `TestAdminSSOLoginRateLimited` |
| Open redirect after login | Only `/gui/` paths | `TestSafeAdminRedirect`, `TestContinueTo` |

The application-user and admin SAML paths use the same service-provider configuration, so the
assertion checks tested on one path apply to both.

## Step-up, branding and shared state

| Scenario | Expected result | Evidence |
|---|---|---|
| Sensitive action without a recent local confirmation | Redirect to step-up | `TestAdminStepUpMiddlewareRequiresSessionMarker` |
| Sensitive action right after SSO | Step-up is still required | **E2E** `TestAdminSSOWithOrganisationOIDC` |
| Step-up with local 2FA enabled | Password and 2FA are both required | `TestAdminStepUpRequiresEnabled2FA` |
| Markup, private logo address or invalid colour in branding | Refused | `TestOrganizationSSOBrandingValidation` |
| Branding of another organisation | Refused | `TestOrganizationSSOBrandingAPI` |
| Redis outage | `503` with `Retry-After`; nothing is accepted from memory | `TestSharedStateFailsClosedDuringOutage`, `TestSSOStartAndExchangeFailClosedDuringOutage`, `TestSAMLIdPReplayStoreOutageReleasesNoAssertion`, `TestAdminSSOCallbacksFailClosedDuringOutage`, `TestAdminStepUpMiddlewareFailsClosedWithoutRedis` |
| The same one-time value on two instances | Exactly one succeeds | `TestOneTimeStateHasOneWinnerAcrossInstances`, `TestSAMLAssertionReplayIsRejectedByAnotherInstance` |

## Browser behaviour

Federation moves the browser between sites, and server-side tests do not see browser rules.
These rules are covered explicitly:

| Rule | Handling | Evidence |
|---|---|---|
| `form-action 'self'` also blocks redirects of a submitted form | Admin SSO leaves the GUI through a page of our own | **E2E** admin SSO tests |
| `SameSite=Strict` cookies are withheld after a redirect from another site | The callback answers with a same-site page | **E2E** admin SSO tests |
| SAML messages are posted with another site's `Origin` | Only the ACS, SSO and SLO `POST` routes skip the CORS origin list; no CORS headers are added | `TestCORSAllowsOnlySAMLMessagesFromOtherSites` |
| The SAML login page needs its script, style and form post | Own Content-Security-Policy for `/saml/idp/` | `TestSecurityHeadersLetFederationPagesWork` |

The E2E browser applies the first two rules in Go. It is not a real browser: repeat one login
per flow in a real browser before tagging a release.

## Unchanged contracts

| Contract | Evidence |
|---|---|
| Registration, login, 2FA, refresh, logout | **E2E** `TestAuthLifecycle` |
| Organisations and user identity | **E2E** `TestOrganizationsAdminAPI`, `TestOrgUserIdentity` |
| Inbound SCIM | **E2E** `TestSCIMProvisioning`; `internal/scim` tests |
| Upstream OIDC/SAML login | `TestOIDCLoginStartAndCallback`, `TestSAMLStartAndACSCallback` and the v2.1 matrix |
| Public and admin SDKs | CI jobs `SDK Contract` and the three SDK jobs |
| OpenAPI document | CI job `OpenAPI Drift` |

## Limits

Deferred to v2.7 or later:

- SCIM outbound provisioning, SCIM Bulk and attribute selection;
- roles and entitlements asserted by an IdP;
- the remaining admin SDK methods, and Java/.NET SDKs;
- IdP-initiated SAML login and logout towards an upstream IdP;
- encrypted assertions and signed AuthnRequests towards an upstream IdP.

Also note:

- SAML logout does not end the Auth API session; the response only confirms the SP's request.
- The client address in an assertion is neither sent nor compared. It is unreliable behind
  proxies and with IPv4/IPv6. The signature, `InResponseTo`, the browser-bound state and the
  replay store bind the response.

## Verification commands

```bash
go test ./... -count=1          # DB_HOST and REDIS_ADDR enable the integration tests
make e2e                        # needs a running API, PostgreSQL and Redis
make migration-inventory
make security
```
