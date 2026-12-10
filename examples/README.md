# Examples

Ready-to-import clients and scripts for the Auth API.

| File | What it is |
|---|---|
| [`auth-api.postman_collection.json`](auth-api.postman_collection.json) | Every endpoint from the OpenAPI spec (163 requests in 20 folders), grouped by area, with the app/admin/JWT headers each route needs |
| [`auth-api.postman_environment.json`](auth-api.postman_environment.json) | Environment with `base_url`, `app_id`, `admin_api_key`, `app_api_key`, `access_token`, `refresh_token` |
| [`email_testing.postman_collection.json`](email_testing.postman_collection.json) | Focused collection for the six email types, SMTP configuration and template preview |
| [`test_emails.sh`](test_emails.sh) | Shell version of the email checks |

## Using the collection

1. Import both files into Postman (*File → Import*), or into Insomnia
   (*Import → From file*) / Bruno (*Import Collection → Postman*). All three understand
   the Postman v2.1 format.
2. Select the **Auth API - local** environment and adjust `base_url` and `app_id`.
3. Run **Auth → User login**. Its test script stores `access_token` and `refresh_token`
   in the collection variables, so the protected folders work from then on.
4. For the admin folders, create an API key in the GUI (*Settings → API keys*) and put it
   in `admin_api_key`. App-scoped folders (`/app/{id}/…`) use `app_api_key`.

Path parameters such as `{{id}}` are collection variables: set them per request from the
list response you are working with.

The collection is for exploring and manual testing. The automated lifecycle check is
`make e2e` (see [Testing](../docs/testing.md#end-to-end-smoke-test)), which drives
register → 2FA → refresh → logout against a running instance.

## Regenerating

`docs/swagger.json` is the source of truth. The collection is generated, not hand-edited:

```bash
python scripts/build_postman_collection.py          # rewrite the collection + environment
python scripts/build_postman_collection.py --check  # what CI runs; fails when stale
```

CI runs the check in the `OpenAPI Drift` job, so adding an endpoint without regenerating
the collection fails the build with the exact command to run.
