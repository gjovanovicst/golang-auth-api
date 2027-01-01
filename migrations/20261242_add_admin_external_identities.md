# Migration: 20261242_add_admin_external_identities

**Date:** 2027-01-01  
**Version:** v2.6.0  
**Type:** Additive schema  
**Breaking:** No

## Overview

Adds the link table for admin GUI SSO. An existing admin account is linked explicitly to an
existing organization SSO provider by the provider's immutable subject. Email is stored for
display/audit only and is never used to resolve or create a link.

## Changes

- `admin_external_identities` with unique `(provider_id, subject)` and
  `(provider_id, admin_id)` constraints, enabled flag and last login timestamp.
- Cascades when either the admin account or the organisation SSO provider is removed.

## Migration files

- `migrations/20261242_add_admin_external_identities.sql`
- `migrations/20261242_add_admin_external_identities_rollback.sql`

## Impact

Apply with `make migrate-up` before enabling admin GUI SSO. The rollback removes admin SSO
links only; existing admin accounts and organisation SSO provider configuration remain.
