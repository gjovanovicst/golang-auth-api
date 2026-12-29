import { strict as assert } from "node:assert";
import test from "node:test";

import { AuthClient } from "../dist/esm/index.js";

const APP_ID = "00000000-0000-0000-0000-000000000001";

function jsonResponse(body, status = 200) {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "content-type": "application/json" },
	});
}

function authenticatedClient(fetchImpl) {
	const client = new AuthClient({
		baseUrl: "http://auth.test",
		appId: APP_ID,
		fetch: fetchImpl,
	});
	client.setTokens({ accessToken: "access-1", refreshToken: "refresh-1" });
	return client;
}

test("profile writes send authenticated JSON bodies", async () => {
	const seen = [];
	const client = authenticatedClient(async (url, init) => {
		seen.push({ url: url.toString(), method: init.method, body: init.body ? JSON.parse(init.body) : undefined });
		if (url.toString().endsWith("/profile") && init.method === "PUT") {
			return jsonResponse({ id: "user-1", email: "user@example.com", name: "New Name", created_at: "2026-01-01T00:00:00Z" });
		}
		return jsonResponse({ message: "ok" });
	});

	const user = await client.updateProfile({ name: "New Name", locale: "en-US" });
	assert.equal(user.name, "New Name");
	await client.updateEmail("new@example.com", "old-password");
	await client.updatePassword("old-password", "new-password");
	await client.setPassword("initial-password");

	assert.equal(seen[0].url, "http://auth.test/profile");
	assert.equal(seen[0].method, "PUT");
	assert.deepEqual(seen[0].body, { name: "New Name", locale: "en-US" });
	assert.deepEqual(seen[1].body, { email: "new@example.com", password: "old-password" });
	assert.deepEqual(seen[2].body, { current_password: "old-password", new_password: "new-password" });
	assert.deepEqual(seen[3].body, { new_password: "initial-password" });
});

test("deleteAccount sends confirmation and clears stored tokens", async () => {
	let seen;
	const client = authenticatedClient(async (url, init) => {
		seen = { url: url.toString(), method: init.method, body: JSON.parse(init.body) };
		return jsonResponse({ message: "deleted" });
	});

	await client.deleteAccount("current-password");

	assert.equal(seen.url, "http://auth.test/profile");
	assert.equal(seen.method, "DELETE");
	assert.deepEqual(seen.body, { password: "current-password", confirm_deletion: true });
	assert.equal(client.tokens, null);
});

test("socialAccounts maps the response and unlink validates the id", async () => {
	const client = authenticatedClient(async (url, init) => {
		if (init.method === "GET" && url.toString().endsWith("/profile/social-accounts")) {
			return jsonResponse({
				social_accounts: [{ id: "social-1", provider: "google", provider_user_id: "g-1" }],
			});
		}
		return jsonResponse({ message: "ok" });
	});

	const accounts = await client.socialAccounts();
	assert.deepEqual(accounts, [{ id: "social-1", provider: "google", provider_user_id: "g-1" }]);
	await client.unlinkSocialAccount("social-1");
	await assert.rejects(() => client.unlinkSocialAccount(""), /social account ID/);
});

test("sessions list, revoke one and revoke all", async () => {
	const calls = [];
	const client = authenticatedClient(async (url, init) => {
		calls.push(`${init.method} ${url}`);
		if (init.method === "GET") {
			return jsonResponse({ sessions: [{ id: "sess-1", ip_address: "203.0.113.1", is_current: true }] });
		}
		return jsonResponse({ message: "ok" });
	});

	const sessions = await client.sessions();
	assert.equal(sessions.length, 1);
	assert.equal(sessions[0].is_current, true);
	await client.revokeSession("sess-1");
	await client.revokeAllSessions();

	assert.deepEqual(calls, [
		"GET http://auth.test/sessions",
		"DELETE http://auth.test/sessions/sess-1",
		"DELETE http://auth.test/sessions",
	]);
	await assert.rejects(() => client.revokeSession(""), /session ID/);
});
