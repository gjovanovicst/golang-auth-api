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

function newClient(fetchImpl) {
	return new AuthClient({ baseUrl: "http://auth.test", appId: APP_ID, fetch: fetchImpl });
}

test("magic-link request and verify", async () => {
	const seen = [];
	const client = newClient(async (url, init) => {
		seen.push({ url: url.toString(), method: init.method, body: JSON.parse(init.body), auth: init.headers.get("Authorization") });
		if (url.toString().endsWith("/magic-link/verify")) {
			return jsonResponse({ access_token: "access-magic", refresh_token: "refresh-magic" });
		}
		return jsonResponse({ message: "sent" });
	});

	await client.requestMagicLink("user@example.com");
	const tokens = await client.verifyMagicLink("magic-token", "00000000-0000-0000-0000-000000000009");

	assert.equal(seen[0].url, "http://auth.test/magic-link/request");
	assert.deepEqual(seen[0].body, { email: "user@example.com" });
	assert.equal(seen[0].auth, null);
	assert.deepEqual(seen[1].body, { token: "magic-token", app_id: "00000000-0000-0000-0000-000000000009" });
	assert.equal(tokens.accessToken, "access-magic");
	assert.equal(client.tokens.refreshToken, "refresh-magic");
	await assert.rejects(() => client.verifyMagicLink(""), /token/);
});

test("passkey list, rename and delete", async () => {
	const seen = [];
	const client = newClient(async (url, init) => {
		seen.push({ url: url.toString(), method: init.method, auth: init.headers.get("Authorization"), body: init.body ? JSON.parse(init.body) : undefined });
		if (init.method === "GET") {
			return jsonResponse({
				passkeys: [
					{
						id: "pk-1",
						name: "Laptop",
						created_at: "2026-01-01T00:00:00Z",
						backup_eligible: true,
						backup_state: true,
						transports: ["internal"],
					},
				],
			});
		}
		return jsonResponse({ message: "ok" });
	});
	client.setTokens({ accessToken: "access-1", refreshToken: "refresh-1" });

	const passkeys = await client.passkeys();
	assert.equal(passkeys.length, 1);
	assert.equal(passkeys[0].name, "Laptop");
	assert.equal(passkeys[0].backup_eligible, true);
	await client.renamePasskey("pk-1", "Work laptop");
	await client.deletePasskey("pk-1");

	assert.deepEqual(
		seen.map((call) => `${call.method} ${call.url}`),
		[
			"GET http://auth.test/passkeys",
			"PUT http://auth.test/passkeys/pk-1",
			"DELETE http://auth.test/passkeys/pk-1",
		],
	);
	assert.equal(seen[0].auth, "Bearer access-1");
	assert.deepEqual(seen[1].body, { name: "Work laptop" });
	await assert.rejects(() => client.renamePasskey("", "name"), /passkey ID/);
	await assert.rejects(() => client.renamePasskey("pk-1", ""), /passkey name/);
	await assert.rejects(() => client.deletePasskey(""), /passkey ID/);
});
