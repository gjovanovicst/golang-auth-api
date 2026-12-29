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

function assertionCredential() {
	return {
		id: "cred-1",
		rawId: new Uint8Array([1, 2, 3]).buffer,
		type: "public-key",
		response: {
			authenticatorData: new Uint8Array([9]).buffer,
			clientDataJSON: new Uint8Array([10]).buffer,
			signature: new Uint8Array([11]).buffer,
			userHandle: null,
		},
	};
}

test("socialLoginUrl carries app_id and optional redirect", () => {
	const client = newClient(async () => jsonResponse({}));
	const url = new URL(client.socialLoginUrl("google", "https://app.example.com/callback"));
	assert.equal(url.origin + url.pathname, "http://auth.test/auth/google/login");
	assert.equal(url.searchParams.get("app_id"), APP_ID);
	assert.equal(url.searchParams.get("redirect_uri"), "https://app.example.com/callback");
	assert.throws(() => client.socialLoginUrl("myspace"), /unsupported social provider/);
});

test("passkeyLogin converts options, calls WebAuthn and stores issued tokens", async () => {
	let seen;
	let finishBody;
	const client = newClient(async (url, init) => {
		if (url.toString().endsWith("/passkey/login/begin")) {
			return jsonResponse({
				options: {
					publicKey: {
						challenge: "AQID",
						allowCredentials: [{ id: "BAUG", type: "public-key" }],
					},
				},
				session_id: "session-1",
			});
		}
		if (url.toString().endsWith("/passkey/login/finish")) {
			finishBody = JSON.parse(init.body);
			return jsonResponse({ access_token: "access-passkey", refresh_token: "refresh-passkey" });
		}
		throw new Error(`unexpected request ${url}`);
	});
	let getOptions;
	const webAuthn = {
		async get(options) {
			getOptions = options;
			return assertionCredential();
		},
		async create() {
			throw new Error("not used");
		},
	};

	const tokens = await client.passkeyLogin({}, webAuthn);
	assert.deepEqual(Array.from(getOptions.publicKey.challenge), [1, 2, 3]);
	assert.deepEqual(Array.from(getOptions.publicKey.allowCredentials[0].id), [4, 5, 6]);
	assert.equal(finishBody.session_id, "session-1");
	assert.equal(finishBody.credential.rawId, "AQID");
	assert.equal(finishBody.credential.response.clientDataJSON, "Cg");
	assert.equal(tokens.refreshToken, "refresh-passkey");
	assert.equal(client.tokens.refreshToken, "refresh-passkey");
});

test("passkeyRegister converts creation options and sends attestation", async () => {
	let finishBody;
	const client = newClient(async (url, init) => {
		if (url.toString().endsWith("/passkey/register/begin")) {
			return jsonResponse({
				options: {
					publicKey: {
						challenge: "AQID",
						user: { id: "BAUG" },
						excludeCredentials: [{ id: "BwgJ" }],
					},
				},
			});
		}
		if (url.toString().endsWith("/passkey/register/finish")) {
			finishBody = JSON.parse(init.body);
			return jsonResponse({ message: "ok" });
		}
		throw new Error(`unexpected request ${url}`);
	});
	client.setTokens({ accessToken: "access-1", refreshToken: "refresh-1" });
	let createOptions;
	const webAuthn = {
		async get() {
			throw new Error("not used");
		},
		async create(options) {
			createOptions = options;
			return {
				id: "cred-reg",
				rawId: new Uint8Array([7, 8]).buffer,
				type: "public-key",
				response: {
					attestationObject: new Uint8Array([12]).buffer,
					clientDataJSON: new Uint8Array([13]).buffer,
					getTransports: () => ["internal"],
				},
			};
		},
	};

	await client.passkeyRegister("Laptop", {}, webAuthn);
	assert.deepEqual(Array.from(createOptions.publicKey.challenge), [1, 2, 3]);
	assert.deepEqual(Array.from(createOptions.publicKey.user.id), [4, 5, 6]);
	assert.deepEqual(Array.from(createOptions.publicKey.excludeCredentials[0].id), [7, 8, 9]);
	assert.equal(finishBody.name, "Laptop");
	assert.equal(finishBody.credential.rawId, "Bwg");
	assert.deepEqual(finishBody.credential.response.transports, ["internal"]);
});

test("passkey2FALogin uses the temporary token and returns tokens", async () => {
	let finishBody;
	const client = newClient(async (url, init) => {
		if (url.toString().endsWith("/2fa/passkey/begin")) {
			assert.deepEqual(JSON.parse(init.body), { temp_token: "temp-1" });
			return jsonResponse({ options: { publicKey: { challenge: "AQID" } } });
		}
		if (url.toString().endsWith("/2fa/passkey/finish")) {
			finishBody = JSON.parse(init.body);
			return jsonResponse({ access_token: "access-2fa", refresh_token: "refresh-2fa" });
		}
		throw new Error(`unexpected request ${url}`);
	});
	const webAuthn = {
		async get() {
			return assertionCredential();
		},
		async create() {
			throw new Error("not used");
		},
	};

	const tokens = await client.passkey2FALogin("temp-1", {}, webAuthn);
	assert.equal(finishBody.temp_token, "temp-1");
	assert.equal(tokens.refreshToken, "refresh-2fa");
});
