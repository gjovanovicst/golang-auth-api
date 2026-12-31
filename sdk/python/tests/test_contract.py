from __future__ import annotations

import json
from pathlib import Path

import pytest

from gj_auth_api import ApiError, AuthClient, verify_webhook_signature

FIXTURE = Path(__file__).resolve().parents[2] / "contract" / "fixture.json"


@pytest.mark.skipif(not FIXTURE.exists(), reason="run `make contract-fixture` first")
def test_public_sdk_live_contract():
    fixture = json.loads(FIXTURE.read_text(encoding="utf-8"))
    with AuthClient(fixture["base_url"], fixture["app_id"]) as client:
        login = client.login(fixture["email"], fixture["password"])
        assert login.challenge is None

        profile = client.profile()
        assert profile.email == fixture["email"]

        client.update_profile({"name": "SDK Contract User"})
        client.sessions()
        client.social_accounts()
        client.trusted_devices()
        client.passkeys()
        client.backup_email_status()
        client.phone_status()

        page = client.activity_logs(limit=5)
        assert page.pagination.limit > 0
        client.activity_log_event_types()
        client.export_activity_logs(format="json")
        client.refresh()

        bad_client = AuthClient(fixture["base_url"], fixture["app_id"])
        with pytest.raises(ApiError) as error:
            bad_client.login(fixture["email"], fixture["password"] + "-wrong")
        assert error.value.status_code == 401
        bad_client.close()

        assert verify_webhook_signature(
            fixture["webhook_secret"],
            fixture["webhook_payload"],
            fixture["webhook_signature"],
        )
        client.logout()

        assert len(fixture["magic_link_tokens"]) >= 3
        with AuthClient(fixture["base_url"], fixture["app_id"]) as magic_client:
            magic_tokens = magic_client.verify_magic_link(fixture["magic_link_tokens"][2])
            assert magic_tokens.access_token
            magic_client.profile()
            magic_client.logout()
