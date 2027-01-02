# Migration: 20261244_add_scim_targets

**Date:** 2027-01-02  
**Version:** v2.7.0  
**Type:** Additive schema  
**Breaking:** No

## Overview

Adds outbound SCIM 2.0 targets: external servers that receive the users and selected teams of
one organisation.

## Changes

- `scim_targets`: one row per target with its base URL, encrypted bearer credential, user scope
  and enabled state. The name is unique per organisation, ignoring case.
- `scim_target_teams`: teams that a target receives as groups.
- Deleting an organisation removes its targets. Deleting an application removes the targets
  scoped to it. Deleting a team only removes it from the selection.

## Migration files

- `migrations/20261244_add_scim_targets.sql`
- `migrations/20261244_add_scim_targets_rollback.sql`

## Impact

Apply with `make migrate-up` before creating a target. No existing table or row is changed.
`WEBHOOK_SECRET_ENCRYPTION_KEY` is required to save a target. The rollback removes the targets
and their credentials; note the base URLs first if they will be created again.
