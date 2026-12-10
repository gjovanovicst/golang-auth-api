#!/usr/bin/env python3
"""Generate the Postman collection and environment from the OpenAPI spec.

`docs/swagger.json` is the source of truth for the public surface (130 paths), so the
collection is generated from it instead of being maintained by hand: every documented
operation becomes a request, grouped by its first tag, with the app/admin headers its
`security` entry asks for.

Usage:
    python scripts/build_postman_collection.py           # rewrite the files
    python scripts/build_postman_collection.py --check   # fail when they are stale

The check runs in CI, next to the OpenAPI drift check, so a new endpoint cannot ship
without appearing in the collection.
"""

import argparse
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SPEC_PATH = ROOT / "docs" / "swagger.json"
COLLECTION_PATH = ROOT / "examples" / "auth-api.postman_collection.json"
ENVIRONMENT_PATH = ROOT / "examples" / "auth-api.postman_environment.json"

SAMPLE_UUID = "00000000-0000-0000-0000-000000000001"
SAMPLE_PASSWORD = "Str0ng!Passw0rd"

# Reading order: the flows an integrator touches first.
TAG_ORDER = [
    "Auth",
    "2FA",
    "Sessions",
    "OIDC",
    "Passkeys",
    "Webhooks",
    "Users",
    "User",
    "Activity Logs",
    "Admin",
    "Admin - RBAC",
    "Admin - Email",
    "Admin - Email Servers",
    "Admin - IP Rules",
    "Admin OIDC",
    "Health",
    "Public",
    "social",
    "sso",
    "auth",
]
METHOD_ORDER = ["get", "post", "put", "patch", "delete"]

SECURITY_HEADERS = {
    "AdminApiKey": ("X-Admin-API-Key", "{{admin_api_key}}"),
    "AppApiKey": ("X-App-API-Key", "{{app_api_key}}"),
    "ApiKeyAuth": ("Authorization", "Bearer {{access_token}}"),
    "AppID": ("X-App-ID", "{{app_id}}"),
}

COLLECTION_DESCRIPTION = """Every endpoint documented in the OpenAPI spec, generated from
`docs/swagger.json`.

## Setup

1. Import this collection and `auth-api.postman_environment.json`.
2. Pick the environment, set `base_url` (default `http://localhost:8080`) and `app_id`.
3. Create an admin API key in the GUI (*Settings → API keys*) and put it in
   `admin_api_key` if you want to call the admin routes.
4. Run **Auth → User login**; its test script stores `access_token` and `refresh_token`
   in the collection variables, so the protected requests work afterwards.

## Conventions

- `{{base_url}}` and the path variables (for example `{{id}}`) are collection variables:
  fill them per run or override them in the environment.
- Admin routes use `X-Admin-API-Key`, app-scoped routes use `X-App-API-Key`, and JWT
  routes use `Authorization: Bearer {{access_token}}` — this mirrors the spec's
  `security` entries.
- Regenerate with `python scripts/build_postman_collection.py` after changing handlers;
  CI fails when the collection and the spec disagree.
"""


def ref_name(ref: str) -> str:
    return ref.rsplit("/", 1)[-1]


def resolve(schema: dict, spec: dict) -> dict:
    if not schema:
        return {}
    if "$ref" in schema:
        return spec.get("definitions", {}).get(ref_name(schema["$ref"]), {})
    return schema


def sample_value(schema: dict, spec: dict, name: str = "", depth: int = 0):
    """Build a minimal example body from a schema: required fields, typed placeholders."""
    schema = resolve(schema, spec)
    schema_type = schema.get("type")

    if schema_type == "array":
        return []
    if schema_type == "object" or "properties" in schema:
        if depth > 3:
            return {}
        properties = schema.get("properties", {})
        required = set(schema.get("required", []))
        body = {}
        for prop_name, prop_schema in properties.items():
            if required and prop_name not in required:
                continue
            body[prop_name] = sample_value(prop_schema, spec, prop_name, depth + 1)
        return body
    if schema_type == "boolean":
        return False
    if schema_type in ("integer", "number"):
        return 0
    if schema_type == "string":
        lowered = name.lower()
        if "password" in lowered:
            return SAMPLE_PASSWORD
        if "email" in lowered:
            return "user@example.com"
        if "url" in lowered:
            return "https://example.com/webhook"
        if schema.get("format") == "uuid" or lowered.endswith("_id") or lowered == "id":
            return SAMPLE_UUID
        if "token" in lowered:
            return ""
        return ""
    return ""


def security_headers(operation: dict, spec: dict) -> list:
    headers = []
    entries = operation.get("security")
    if entries is None:
        entries = spec.get("security") or []
    seen = set()
    for entry in entries:
        for scheme in entry:
            header = SECURITY_HEADERS.get(scheme)
            if header and header[0] not in seen:
                headers.append({"key": header[0], "value": header[1]})
                seen.add(header[0])
    return headers


def token_test_script(path: str):
    if path not in ("/login", "/refresh-token", "/2fa/login-verify"):
        return None
    return [
        "const data = pm.response.json();",
        "if (data.access_token) { pm.collectionVariables.set('access_token', data.access_token); }",
        "if (data.refresh_token) { pm.collectionVariables.set('refresh_token', data.refresh_token); }",
    ]


def build_request(path: str, method: str, operation: dict, spec: dict, variables: set) -> dict:
    raw_path = path
    for param in re.findall(r"\{([^}]+)\}", path):
        raw_path = raw_path.replace("{%s}" % param, "{{%s}}" % param)
        variables.add(param)

    headers = []
    # The app-context middleware requires X-App-ID on every public route (health and
    # login included). Admin, GUI, OIDC and Swagger routes carry the app in the path
    # or use an admin key instead.
    if not path.startswith(("/admin", "/gui", "/oidc", "/swagger")):
        headers.append({"key": "X-App-ID", "value": "{{app_id}}"})

    body_param = next((p for p in operation.get("parameters", []) if p.get("in") == "body"), None)
    if body_param:
        headers.append({"key": "Content-Type", "value": "application/json"})

    for header in security_headers(operation, spec):
        if not any(existing["key"] == header["key"] for existing in headers):
            headers.append(header)

    request = {
        "method": method.upper(),
        "header": headers,
        "url": {
            "raw": "{{base_url}}" + raw_path,
            "host": ["{{base_url}}"],
            "path": [segment for segment in raw_path.strip("/").split("/") if segment],
        },
    }

    if body_param:
        request["body"] = {
            "mode": "raw",
            "raw": json.dumps(sample_value(body_param.get("schema", {}), spec), indent=2),
            "options": {"raw": {"language": "json"}},
        }

    item = {"name": operation.get("summary") or "%s %s" % (method.upper(), path), "request": request}

    description = operation.get("description") or ""
    if description:
        item["description"] = description.strip() + "\n\n`" + method.upper() + " " + path + "`"

    script = token_test_script(path)
    if script:
        item["event"] = [{"listen": "test", "script": {"type": "text/javascript", "exec": script}}]

    return item


def build_collection() -> dict:
    spec = json.loads(SPEC_PATH.read_text(encoding="utf-8"))
    variables = {"base_url", "app_id", "admin_api_key", "app_api_key", "access_token", "refresh_token"}
    path_variables = set()

    folders = {}
    for path, operations in sorted(spec.get("paths", {}).items()):
        for method in METHOD_ORDER:
            operation = operations.get(method)
            if not operation:
                continue
            tags = operation.get("tags") or ["Other"]
            tag = tags[0]
            folders.setdefault(tag, []).append(build_request(path, method, operation, spec, path_variables))

    ordered_tags = [tag for tag in TAG_ORDER if tag in folders]
    ordered_tags += sorted(tag for tag in folders if tag not in TAG_ORDER)

    items = []
    names = set()
    for tag in ordered_tags:
        requests = folders[tag]
        for request in requests:
            name = request["name"]
            if name in names:
                request["name"] = "%s (%s)" % (name, request["request"]["method"])
            names.add(request["name"])
        items.append({"name": tag, "item": requests})

    collection_variables = [
        {"key": "base_url", "value": "http://localhost:8080"},
        {"key": "app_id", "value": SAMPLE_UUID},
        {"key": "admin_api_key", "value": ""},
        {"key": "app_api_key", "value": ""},
        {"key": "access_token", "value": ""},
        {"key": "refresh_token", "value": ""},
    ]
    for name in sorted(path_variables - variables):
        collection_variables.append({"key": name, "value": ""})

    return {
        "info": {
            "name": "Auth API",
            "description": COLLECTION_DESCRIPTION,
            "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json",
        },
        "variable": collection_variables,
        "item": items,
    }


def build_environment() -> dict:
    return {
        "name": "Auth API - local",
        "values": [
            {"key": "base_url", "value": "http://localhost:8080", "enabled": True},
            {"key": "app_id", "value": SAMPLE_UUID, "enabled": True},
            {"key": "admin_api_key", "value": "", "enabled": True},
            {"key": "app_api_key", "value": "", "enabled": True},
            {"key": "access_token", "value": "", "enabled": True},
            {"key": "refresh_token", "value": "", "enabled": True},
        ],
        "_postman_variable_scope": "environment",
    }


def count_requests(collection: dict) -> int:
    total = 0
    for folder in collection["item"]:
        total += len(folder.get("item", []))
    return total


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="fail when the committed files are stale")
    args = parser.parse_args()

    collection = build_collection()
    environment = build_environment()

    collection_json = json.dumps(collection, indent=2, ensure_ascii=False) + "\n"
    environment_json = json.dumps(environment, indent=2, ensure_ascii=False) + "\n"

    if args.check:
        stale = []
        for path, rendered in ((COLLECTION_PATH, collection_json), (ENVIRONMENT_PATH, environment_json)):
            if not path.exists() or path.read_text(encoding="utf-8") != rendered:
                stale.append(path.relative_to(ROOT).as_posix())
        if stale:
            print("stale: " + ", ".join(stale))
            print("run: python scripts/build_postman_collection.py")
            return 1
        print("Postman collection is in sync (%d requests)." % count_requests(collection))
        return 0

    COLLECTION_PATH.parent.mkdir(parents=True, exist_ok=True)
    COLLECTION_PATH.write_text(collection_json, encoding="utf-8")
    ENVIRONMENT_PATH.write_text(environment_json, encoding="utf-8")

    print(
        "wrote %s (%d requests in %d folders) and %s"
        % (
            COLLECTION_PATH.relative_to(ROOT).as_posix(),
            count_requests(collection),
            len(collection["item"]),
            ENVIRONMENT_PATH.relative_to(ROOT).as_posix(),
        )
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())

