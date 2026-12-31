import { strict as assert } from "node:assert";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import test from "node:test";

import { ApiError, AuthClient, verifyWebhookSignature } from "../dist/esm/index.js";

function loadFixture() {
	const path =
		process.env.CONTRACT_FIXTURE_FILE ?? fileURLToPath(new URL("../../contract/fixture.json", import.meta.url));
	const fixture = JSON.parse(readFileSync(path, "utf8"));
	assert.ok(fixture.base_url && fixture.app_id && fixture.email && fixture.password, "fixture is incomplete");
	return fixture;
}

test("public SDK live contract", async () => {
	const fixture = loadFixture();
	const client = new AuthClient({ baseUrl: fixture.base_url, appId: fixture.app_id });

	const login = await client.login(fixture.email, fixture.password);
	assert.equal(login.challenge, undefined, "fixture unexpectedly requires 2FA");

	const profile = await client.profile();
	assert.equal(profile.email, fixture.email);

	await client.updateProfile({ name: "SDK Contract User" });
	await client.sessions();
	await client.socialAccounts();
	await client.trustedDevices();
	await client.passkeys();
	await client.backupEmailStatus();
	await client.phoneStatus();

	const page = await client.activityLogs({ limit: 5 });
	assert.ok(page.pagination.limit > 0, "activity-log pagination was not populated");
	await client.activityLogEventTypes();
	await client.exportActivityLogs({ format: "json" });
	await client.refresh();

	const badClient = new AuthClient({ baseUrl: fixture.base_url, appId: fixture.app_id });
	await assert.rejects(
		() => badClient.login(fixture.email, `${fixture.password}-wrong`),
		(error) => ApiError.isStatus(error, 401),
	);

	assert.equal(
		await verifyWebhookSignature(fixture.webhook_secret, fixture.webhook_payload, fixture.webhook_signature),
		true,
	);
	await client.logout();

	assert.ok(Array.isArray(fixture.magic_link_tokens) && fixture.magic_link_tokens.length >= 3, "fixture needs three magic-link tokens");
	const magicClient = new AuthClient({ baseUrl: fixture.base_url, appId: fixture.app_id });
	const magicTokens = await magicClient.verifyMagicLink(fixture.magic_link_tokens[1]);
	assert.ok(magicTokens.accessToken, "magic-link login returned no access token");
	await magicClient.profile();
	await magicClient.logout();
});
