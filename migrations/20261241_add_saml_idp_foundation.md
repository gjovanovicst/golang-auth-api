# Migration: 20261241_add_saml_idp_foundation

**Date:** 2027-01-01  
**Version:** v2.6.0  
**Type:** Additive schema  
**Breaking:** No

## Overview

Adds the persistence foundation for Auth API acting as a SAML 2.0 identity provider for
applications. This is the first v2.6 federation slice; the assertion/SSO flow follows in a
separate PR.

## Changes

- `saml_idp_configs` — one row per application with enabled state, effective/overridden
  entity ID, encrypted signing key and bounded previous-certificate overlap state.
- `saml_service_providers` — registered SP entity ID, ACS/SLO URLs, NameID format,
  attribute mapping, raw imported metadata and extracted signing certificates.

No existing table is altered. Signing private keys are stored encrypted by the application
keyring and are never returned by the admin API or metadata endpoint.

## Migration files

- `migrations/20261241_add_saml_idp_foundation.sql`
- `migrations/20261241_add_saml_idp_foundation_rollback.sql`

## Impact

Apply with `make migrate-up` before enabling the feature. The rollback only drops the two
new tables; disable app SAML IdP configuration first if the data must be retained. The
migration is safe for rolling deployments because it adds no columns or constraints to
existing tables.
