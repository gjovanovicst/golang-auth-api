# Migration: 20261243_add_org_sso_branding

**Date:** 2027-01-01  
**Version:** v2.6.0  
**Type:** Additive schema  
**Breaking:** No

## Overview

Adds optional per-organisation branding for SSO login surfaces: display name, HTTPS logo
URL, primary colour and secondary colour. Empty values fall back to the current organisation
name and the deployment theme.

## Changes

- `organization_sso_branding` keyed by `organization_id` (one row per organisation).
- Cascades when the organisation is deleted.

## Migration files

- `migrations/20261243_add_org_sso_branding.sql`
- `migrations/20261243_add_org_sso_branding_rollback.sql`

## Impact

Apply with `make migrate-up` before configuring branding. No existing organisation, domain,
provider or policy rows are changed. The rollback removes branding only; organisations and
SSO configuration remain.
