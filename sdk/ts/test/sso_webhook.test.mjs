import { strict as assert } from "node:assert";
import { createHmac } from "node:crypto";
import test from "node:test";

import {
	AuthClient,
	WEBHOOK_SIGNATURE_HEADER,
	WEBHOOK_SIGNATURE_PREFIX,
	signWebhookPayload,
	verifyWebhookSignature,
} from "../dist/esm/index.js";

const APP_ID = "00000000-0000-0000-0000-000000000001";
const SECRET = "whsec_test_secret";
const PAYLOAD = '{"id":"evt_1","type":"user.registered"}';
const SIGNATURE =
	"sha256=aadea9440217331e89af319cd26879b445820d279577cff5965d77ca2ec14ab9";

function jsonResponse(body, status = 200) {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "content-type": "application/json" },
	});
}

function newClient(fetchImpl) {
	return new AuthClient({ baseUrl: "http://auth.test", appId: APP_ID, fetch: fetchImpl });
}

test("ssoProviders returns the public provider list", async () => {
	let seen;
	const client = newClient(async (url, init) => {
		seen = { url, init };
		return jsonResponse({
			providers: [{ id: "provider-1", name: "Acme OIDC", kind: "oidc" }],
			sso_required: true,
		});
	});

	const list = await client.ssoProviders();

	assert.equal(seen.url, `http://auth.test/auth/sso/${APP_ID}/providers`);
	assert.equal(seen.init.method, "GET");
	assert.deepEqual(list, {
		providers: [{ id: "provider-1", name: "Acme OIDC", kind: "oidc" }],
		sso_required: true,
	});
});

test("ssoStartUrl builds a browser URL without a request", () => {
	let called = false;
	const client = newClient(async () => {
		called = true;
		return jsonResponse({});
	});

	const url = client.ssoStartUrl("provider-1", "https://app.example.com/callback");
	assert.equal(
		url,
		`http://auth.test/auth/sso/${APP_ID}/provider-1/start?redirect_uri=https%3A%2F%2Fapp.example.com%2Fcallback`,
	);
	assert.equal(called, false);
	assert.throws(() => client.ssoStartUrl(""), /provider ID/);
});

test("exchangeSSO redeems a code with browser credentials and stores tokens", async () => {
	let seen;
	const client = newClient(async (url, init) => {
		seen = { url, init };
		return jsonResponse({ access_token: "access-sso", refresh_token: "refresh-sso" });
	});

	const tokens = await client.exchangeSSO("sso-code-1");

	assert.equal(seen.url, "http://auth.test/auth/sso/exchange");
	assert.equal(seen.init.method, "POST");
	assert.equal(seen.init.credentials, "include");
	assert.deepEqual(JSON.parse(seen.init.body), { code: "sso-code-1" });
	assert.equal(tokens.refreshToken, "refresh-sso");
	assert.equal(client.tokens.refreshToken, "refresh-sso");
	await assert.rejects(() => client.exchangeSSO(""), /SSO code/);
});

test("webhook signature helpers match the server format", async () => {
	assert.equal(WEBHOOK_SIGNATURE_HEADER, "X-Webhook-Signature");
	assert.equal(WEBHOOK_SIGNATURE_PREFIX, "sha256=");
	assert.equal(await signWebhookPayload(SECRET, PAYLOAD), SIGNATURE);

	const expected = createHmac("sha256", SECRET).update(PAYLOAD).digest("hex");
	assert.equal(SIGNATURE, `sha256=${expected}`);
	assert.equal(await verifyWebhookSignature(SECRET, PAYLOAD, SIGNATURE), true);
	assert.equal(
		await verifyWebhookSignature(SECRET, PAYLOAD, `sha256=${expected.toUpperCase()}`),
		true,
	);
	assert.equal(await verifyWebhookSignature(SECRET, PAYLOAD + " ", SIGNATURE), false);
	assert.equal(await verifyWebhookSignature(SECRET, PAYLOAD, `sha1=${expected}`), false);
	assert.equal(await verifyWebhookSignature(SECRET, PAYLOAD, "sha256=zz"), false);
	assert.equal(await verifyWebhookSignature("", PAYLOAD, SIGNATURE), false);
	assert.equal(await verifyWebhookSignature(SECRET, PAYLOAD, ""), false);
});
