# Documentation

Complete documentation for the Authentication API.

---

## Getting Started

| Document | Description |
|----------|-------------|
| [Getting Started](getting-started.md) | Installation, prerequisites, and first steps |
| [Configuration](configuration.md) | Environment variables, OAuth, and logging config |
| [Admin GUI](admin-gui.md) | Setting up and using the admin panel |
| [AI Assistant](user/deploy/27-admin-assistant.md) | Admin AI assistant setup, tools, privacy, safety and runbook |

---

## Using the API

| Document | Description |
|----------|-------------|
| [API Endpoints](api-endpoints.md) | Full endpoint reference and authentication flows |
| [API Reference (detailed)](API.md) | Complete request/response schemas and examples |
| [SDK parity and compatibility](user/integrate/18-sdk-compatibility.md) | Go/TypeScript/Python support matrix, versioning and browser boundaries |
| [Multi-Tenancy](multi-tenancy.md) | Tenant/app management, data isolation, OAuth per-app |
| [Enterprise SSO (OIDC)](user/deploy/28-enterprise-sso.md) | Organisation OIDC federation, JIT, security and admin API |
| [Enterprise SSO (SAML)](user/deploy/29-enterprise-sso-saml.md) | SAML IdP metadata, SP endpoints, AuthnRequest/ACS login and JIT |
| [Enterprise SSO policy](user/deploy/30-enterprise-sso-policy.md) | Org/app `required` policy, password enforcement, break-glass |
| [SSO admin GUI and IdP setup](user/deploy/31-enterprise-sso-admin-gui-idp-setup.md) | Enterprise SSO GUI, Entra/Okta/Keycloak, support runbook |
| [Federation operations runbook](user/deploy/32-federation-operations-runbook.md) | IdP/cert/key rotation, outage, break-glass, incident and rollback |
| [AI operations runbook](user/deploy/33-ai-operations-runbook.md) | Admin AI provider/BYO, budgets, usage, key rotation and rollback |
| [Reliability verification and failure drills](user/deploy/34-reliability-verification.md) | Fast load smoke, scheduled soak/failure drills, evidence template |
| [Capacity, SLOs and incident recovery](user/deploy/35-capacity-slo-runbooks.md) | Capacity sizing, SLO/alert targets and dependency incident runbooks |
| [SAML IdP for applications](user/deploy/36-saml-idp.md) | App-scoped SAML 2.0 IdP metadata, SP registration, SSO/SLO |
| [Admin GUI SSO](user/deploy/37-admin-gui-sso.md) | Organisation IdP sign-in for explicitly linked admins |
| [SSO login branding](user/deploy/38-sso-login-branding.md) | Organisation-scoped SSO display name, logo and colours |
| [Admin step-up authentication](user/deploy/39-admin-step-up.md) | Sensitive-mutation re-authentication, protected-action matrix and rollback |
| [Outbound SCIM targets](user/deploy/40-scim-targets.md) | External SCIM 2.0 servers that receive users and teams of an organisation |
| [Activity Logging](activity-logging.md) | Smart logging, anomaly detection, retention policies |
| [Swagger UI](http://localhost:8080/swagger/index.html) | Interactive API docs (when running) |

> **New in this release:** WebAuthn/passkeys, magic link login, RBAC, session management, and social account linking endpoints are all documented in the [API Endpoints](api-endpoints.md) and [API Reference](API.md).

---

## Development

| Document | Description |
|----------|-------------|
| [Project Structure](project-structure.md) | Codebase layout and key files |
| [Architecture](ARCHITECTURE.md) | System design, patterns, and layers |
| [Database Migrations](database-migrations.md) | Migration system, commands, and creating migrations |
| [Testing](testing.md) | Running tests, coverage, and pre-commit checks |
| [Makefile Reference](makefile-reference.md) | All available make commands |
| [Contributing](../CONTRIBUTING.md) | Contribution process and standards |
| [Code of Conduct](../CODE_OF_CONDUCT.md) | Community guidelines |
| [Roadmap](../ROADMAP.md) | What ships next and how work is prioritised |
| [Governance](../GOVERNANCE.md) | Maintainers, decisions and release policy |

---

## Feature Guides

### Activity Logging
- [Activity Logging Guide](features/ACTIVITY_LOGGING_GUIDE.md) - Complete guide
- [Quick Setup](features/QUICK_SETUP_LOGGING.md) - Quick setup instructions
- [Smart Logging Implementation](features/SMART_LOGGING_IMPLEMENTATION.md) - Implementation details
- [Smart Logging Reference](features/SMART_LOGGING_QUICK_REFERENCE.md) - Quick reference card

### Social Authentication
- [Social Login Data Storage](features/SOCIAL_LOGIN_DATA_STORAGE.md) - How social login data is handled
- [Quick Reference](features/QUICK_REFERENCE_SOCIAL_DATA.md) - Social data quick reference
- [Troubleshooting](features/TROUBLESHOOTING_SOCIAL_LOGIN.md) - Common issues and fixes

### Profile Management
- [Profile Management](features/PROFILE_MANAGEMENT_IMPLEMENTATION.md) - Profile management guide
- [Profile Sync on Login](features/PROFILE_SYNC_ON_LOGIN.md) - Profile synchronization
- [Profile Sync Reference](features/PROFILE_SYNC_QUICK_REFERENCE.md) - Quick reference

### Security
- [Federation Security Matrix](features/FEDERATION_SECURITY_MATRIX.md) - OIDC/SAML/SCIM/security test and control matrix
- [Enterprise Identity Security Matrix](features/ENTERPRISE_IDENTITY_SECURITY_MATRIX.md) - SAML IdP, admin SSO, step-up and HA state matrix
- [AI Operations Security Matrix](features/AI_OPERATIONS_SECURITY_MATRIX.md) - AI settings, budgets, usage, rotation and diagnostics matrix
- [Token Blacklisting](features/SECURITY_TOKEN_BLACKLISTING.md) - Token blacklisting system
- [Security Patches](features/SECURITY_PATCH_SUMMARY.md) - Security patches and updates

---

## Setup Guides

- [Environment Variables](guides/ENV_VARIABLES.md) - Complete environment variable reference
- [Validation Endpoint](guides/auth-api-validation-endpoint.md) - Auth validation endpoint guide
- [Multi-App OAuth Config](guides/multi-app-oauth-config.md) - Per-application OAuth setup
- [Nancy Setup](guides/NANCY_SETUP.md) - Dependency vulnerability scanner setup

---

## Database & Migrations

- [Migration Documentation Index](migrations/README.md) - Migration system overview
- [User Guide](migrations/USER_GUIDE.md) - How to run migrations
- [Upgrade Guide](migrations/UPGRADE_GUIDE.md) - Version upgrade instructions
- [Quick Reference](migrations/MIGRATION_QUICK_REFERENCE.md) - Command cheat sheet
- [Docker Migrations](migrations/MIGRATIONS_DOCKER.md) - Docker-specific commands
- [Migration Strategy](migrations/MIGRATION_STRATEGY.md) - Migration planning

---

## Reference

- [Pre-Release Migration Guide](BREAKING_CHANGES.md) - For early fork users upgrading
- [Changelog](../CHANGELOG.md) - Version history and release notes
- [v2.1.0 Release Notes](releases/v2.1.0.md) - Enterprise federation release
- [v2.2.0 Release Notes](releases/v2.2.0.md) - AI operations release
- [v2.3.0 Release Notes](releases/v2.3.0.md) - SDKs and developer experience release
- [v2.6.1 Release Notes](releases/v2.6.1.md) - Social login, admin magic link and SSO provider name fixes
- [v2.6.0 Release Notes](releases/v2.6.0.md) - Enterprise identity release
- [v2.5.0 Release Notes](releases/v2.5.0.md) - SDK 0.2.0 and admin clients server release alignment
- [SDK v0.2.0 Release Notes](releases/sdk-v0.2.0.md) - SDK 0.2.0 public parity, async Python, admin/SCIM and npm OIDC
- [SDK v0.1.0 Release Notes](releases/sdk-v0.1.0.md) - Go, TypeScript and Python SDK releases
- [Security Policy](../SECURITY.md) - Vulnerability reporting

---

## Quick Lookup

| I want to... | Go to |
|--------------|-------|
| Set up the project | [Getting Started](getting-started.md) |
| Configure environment | [Configuration](configuration.md) |
| See API endpoints | [API Endpoints](api-endpoints.md) |
| Set up social login | [Configuration - OAuth](configuration.md#social-authentication) |
| Set up passkeys/WebAuthn | [Configuration - WebAuthn](configuration.md#webauthn--passkeys) |
| Set up magic link login | [API Endpoints - Magic Link](api-endpoints.md#magic-link-login) |
| Manage roles & permissions | [API Endpoints - RBAC](api-endpoints.md#rbac-administration) |
| Manage sessions | [API Endpoints - Sessions](api-endpoints.md#session-management) |
| Link social accounts | [API Endpoints - Social Linking](api-endpoints.md#social-account-linking) |
| Manage tenants/apps | [Multi-Tenancy](multi-tenancy.md) |
| Use the admin panel | [Admin GUI](admin-gui.md) |
| Run database migrations | [Database Migrations](database-migrations.md) |
| Run tests | [Testing](testing.md) |
| Contribute code | [Contributing](../CONTRIBUTING.md) |
| Understand the architecture | [Architecture](ARCHITECTURE.md) |
| See all make commands | [Makefile Reference](makefile-reference.md) |
| Configure logging | [Activity Logging](activity-logging.md) |
| Troubleshoot social login | [Troubleshooting](features/TROUBLESHOOTING_SOCIAL_LOGIN.md) |
