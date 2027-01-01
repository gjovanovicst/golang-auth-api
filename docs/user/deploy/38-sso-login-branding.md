# SSO login branding

**Status:** v2.6. Organisation-scoped branding is available for SSO discovery and login
surfaces. It is separate from per-application login branding: application branding remains
on `GET /app-config/:app_id` and the hosted OIDC pages.

## What can be configured

An organisation may set:

| Field | Limit / format | Fallback when empty |
|---|---|---|
| Display name | 100 characters; plain text, no control characters or `<`/`>` | Current organisation name |
| Logo URL | HTTPS public image URL, max 2048 characters; no credentials, localhost, `.local`/`.internal`/`.home.arpa`, private/link-local/CGNAT literal addresses | No logo; the deployment icon is used |
| Primary colour | `#RGB` or `#RRGGBB` | Deployment theme primary colour |
| Secondary colour | `#RGB` or `#RRGGBB` | Deployment theme secondary colour |

Values are stored in `organization_sso_branding` (migration `20261243`, one row per
organisation). Empty values are omitted from the row or remove the whole row when all fields
are empty. No raw HTML, data URLs, CSS expressions or script URLs are accepted.

## Configure in the admin GUI

Open **Security → Enterprise SSO → SSO login branding** (`/gui/enterprise-sso`). The form
shows the stored values and the effective display-name fallback. **Save branding** validates
and stores the values; **Remove branding** restores the organisation-name/deployment-theme
fallback. Only organisation owners and super-admins can change branding, and successful
mutations are recorded as `ADMIN_ACTION` activity entries.

## Configure via the admin API

The endpoints follow the existing organisation-scoped enterprise SSO API:

```bash
BASE=http://localhost:8080
ORG=00000000-0000-0000-0000-000000000001
ADMIN="X-Admin-API-Key: <admin-key>"

# View stored values and the effective display-name fallback.
curl -sS "$BASE/admin/organizations/$ORG/sso-branding" -H "$ADMIN"

# Create or replace the branding. Empty optional fields fall back to the defaults.
curl -sS -X PUT "$BASE/admin/organizations/$ORG/sso-branding" \
  -H "$ADMIN" -H 'Content-Type: application/json' -d '{
    "display_name": "Acme SSO",
    "logo_url": "https://cdn.example.com/acme-logo.png",
    "primary_color": "#4f46e5",
    "secondary_color": "#0ea5e9"
  }'

# Remove custom branding and restore the fallback.
curl -sS -X DELETE "$BASE/admin/organizations/$ORG/sso-branding" -H "$ADMIN"
```

`GET` and `PUT` return `organization_name`, stored `display_name`, `effective_display_name`,
optional logo/colours, `has_branding` and `updated_at`. The route is scoped to the active
organisation; an organisation-bound key cannot read or change another organisation's
branding.

## Public login surfaces

`GET /auth/sso/{app_id}/providers` keeps the existing `providers` and `sso_required` fields
and adds a safe `branding` object:

```json
{
  "providers": [{"id": "...", "name": "Corp IdP", "kind": "oidc"}],
  "sso_required": false,
  "branding": {
    "display_name": "Acme SSO",
    "logo_url": "https://cdn.example.com/acme-logo.png",
    "primary_color": "#4f46e5",
    "secondary_color": "#0ea5e9"
  }
}
```

The response always includes `display_name` (falling back to the organisation name). An
application frontend can use the branding when rendering its SSO login surface; it should
fall back to the application/deployment theme when optional fields are absent.

The admin GUI SSO discovery page uses the same resolved branding (logo, display name and
colours) after an email domain has selected the organisation. The initial admin login page
has no organisation context and keeps the deployment defaults.

## Validation and security

- Profile fields are trimmed; invalid input returns a safe `400`/validation message on the
  admin API and in the GUI panel.
- The logo URL must use `https`, must contain a public host and must not contain embedded
  credentials. Private, loopback, link-local, multicast, unspecified and CGNAT literal
  addresses are rejected. The URL is never fetched by the server.
- Display names reject control characters and markup delimiters, and templates still
  auto-escape every value. Colour tokens are restricted to short hex values before being
  placed in a CSS custom property.
- The public discovery response contains only the resolved branding and existing provider
  id/name/kind fields; no provider secrets, domain configuration or issuer data are added.

## Fallbacks and removal

If no row exists, both the display name and theme fall back safely. If only the display
name is empty, the current organisation name is used even if the organisation is renamed
later. Deleting the row (or submitting all-empty branding) makes the fallback effective
immediately for the next discovery request. Deleting the organisation cascades the branding
row.

## Audit and migration

The admin API and GUI mutations are covered by the existing `ADMIN_ACTION` audit trail.
Apply `migrations/20261243_add_org_sso_branding.sql` before saving branding; the rollback
sibling drops only `organization_sso_branding`. No existing organisation, domain, provider
or policy rows are changed.
