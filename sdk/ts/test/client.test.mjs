import { strict as assert } from "node:assert";
import { createSign, generateKeyPairSync } from "node:crypto";
import test from "node:test";

import { ApiError, AuthClient, generatePkce, IdTokenError, MemoryTokenStorage } from "../dist/esm/index.js";

const APP_ID = "00000000-0000-0000-0000-000000000001";

function fakeJwt(expSecondsFromNow) {
	const header = Buffer.from(JSON.stringify({ alg: "HS256", typ: "JWT" })).toString("base64url");
	const payload = Buffer.from(JSON.stringify({ exp: Math.floor(Date.now() / 1000) + expSecondsFromNow })).toString("base64url");
	return `${header}.${payload}.signature`;
}

function jsonResponse(body, status = 200, headers = {}) {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "content-type": "application/json", ...headers },
	});
}

function newClient(fetchImpl, options = {}) {
	return new AuthClient({ baseUrl: "http://auth.test", appId: APP_ID, fetch: fetchImpl, ...options });
}

test("constructor validates its input", () => {
	assert.throws(() => new AuthClient({ baseUrl: "not-a-url", appId: APP_ID }), /absolute/);
	assert.throws(() => new AuthClient({ baseUrl: "http://auth.test", appId: "" }), /appId/);
});

test("register sends the app context and JSON body", async () => {
	let seen;
	const client = newClient(async (url, init) => {
		seen = { url, init };
		return jsonResponse({ message: "ok" }, 201);
	});

	await client.register("user@example.com", "Str0ng!Passw0rd");

	assert.equal(seen.url, "http://auth.test/register");
	assert.equal(seen.init.method, "POST");
	assert.equal(seen.init.headers.get("X-App-ID"), APP_ID);
	assert.equal(seen.init.headers.get("Content-Type"), "application/json");
	assert.deepEqual(JSON.parse(seen.init.body), { email: "user@example.com", password: "Str0ng!Passw0rd" });
});

test("login stores the tokens and reads the exp claim", async () => {
	const access = fakeJwt(3600);
	const client = newClient(async () => jsonResponse({ access_token: access, refresh_token: "refresh-1" }));

	const result = await client.login("user@example.com", "Str0ng!Passw0rd");

	assert.ok(result.tokens);
	assert.equal(client.tokens.accessToken, access);
	assert.ok(client.tokens.expiresAt > Date.now() / 1000, "expected a future expiresAt");
});

test("login returns the 2FA challenge without storing tokens", async () => {
	const client = newClient(async () =>
		jsonResponse({ requires_2fa: true, temp_token: "temp-1", method: "totp", sms_recovery_available: true }, 202),
	);

	const result = await client.login("user@example.com", "Str0ng!Passw0rd");

	assert.ok(result.challenge);
	assert.equal(result.challenge.tempToken, "temp-1");
	assert.equal(result.challenge.method, "totp");
	assert.equal(result.challenge.smsRecoveryAvailable, true);
	assert.equal(client.tokens, null);
});

test("verify2FALogin stores the issued tokens", async () => {
	let body;
	const client = newClient(async (_url, init) => {
		body = JSON.parse(init.body);
		return jsonResponse({ access_token: "access-2", refresh_token: "refresh-2" });
	});

	await client.verify2FALogin("temp-1", "123456");

	assert.deepEqual(body, { temp_token: "temp-1", code: "123456" });
	assert.equal(client.tokens.refreshToken, "refresh-2");
});

test("a 401 triggers one refresh and a retry", async () => {
	let profileCalls = 0;
	let refreshCalls = 0;
	const client = newClient(async (url, init) => {
		if (url.endsWith("/profile")) {
			profileCalls += 1;
			if (init.headers.get("Authorization") === "Bearer old") {
				return jsonResponse({ error: "expired" }, 401);
			}
			return jsonResponse({ id: "u1", email: "user@example.com" });
		}
		if (url.endsWith("/refresh-token")) {
			refreshCalls += 1;
			return jsonResponse({ access_token: "new", refresh_token: "refresh-2" });
		}
		throw new Error(`unexpected url ${url}`);
	});
	client.setTokens({ accessToken: "old", refreshToken: "refresh-1" });

	const user = await client.profile();

	assert.equal(user.email, "user@example.com");
	assert.equal(profileCalls, 2);
	assert.equal(refreshCalls, 1);
	assert.equal(client.tokens.refreshToken, "refresh-2");
});

test("concurrent 401s share a single refresh request", async () => {
	let refreshCalls = 0;
	const client = newClient(async (url, init) => {
		if (url.endsWith("/profile")) {
			return init.headers.get("Authorization") === "Bearer new"
				? jsonResponse({ id: "u1", email: "user@example.com" })
				: jsonResponse({ error: "expired" }, 401);
		}
		if (url.endsWith("/refresh-token")) {
			refreshCalls += 1;
			await new Promise((resolve) => setTimeout(resolve, 10));
			return jsonResponse({ access_token: "new", refresh_token: "refresh-2" });
		}
		throw new Error(`unexpected url ${url}`);
	});
	client.setTokens({ accessToken: "old", refreshToken: "refresh-1" });

	await Promise.all([client.profile(), client.profile(), client.profile()]);

	assert.equal(refreshCalls, 1, "three parallel requests must share one refresh");
});

test("a failed refresh signs the user out", async () => {
	const client = newClient(async (url) => {
		if (url.endsWith("/profile")) return jsonResponse({ error: "expired" }, 401);
		return jsonResponse({ error: "invalid refresh token" }, 401);
	});
	client.setTokens({ accessToken: "old", refreshToken: "refresh-1" });

	await assert.rejects(() => client.profile(), (error) => ApiError.isStatus(error, 401));
	assert.equal(client.tokens, null, "the store must be cleared after a failed refresh");
});

test("logout clears the token storage", async () => {
	let body;
	const client = newClient(async (_url, init) => {
		body = JSON.parse(init.body);
		return jsonResponse({ message: "logged out" });
	});
	client.setTokens({ accessToken: "access-1", refreshToken: "refresh-1" });

	await client.logout();

	assert.equal(body.refresh_token, "refresh-1");
	assert.equal(client.tokens, null);
});

test("only idempotent requests are retried", async () => {
	let getCalls = 0;
	let postCalls = 0;
	const client = newClient(async (url) => {
		if (url.includes("/verify-email")) {
			getCalls += 1;
			return getCalls === 1 ? jsonResponse({ error: "boom" }, 502) : jsonResponse({ ok: true });
		}
		postCalls += 1;
		return jsonResponse({ error: "boom" }, 500);
	});

	await client.verifyEmail("token-1");
	assert.equal(getCalls, 2, "the GET should be retried once");

	await assert.rejects(() => client.register("user@example.com", "Str0ng!Passw0rd"));
	assert.equal(postCalls, 1, "the POST must not be retried");
});

test("errors expose status, message and request id", async () => {
	const client = newClient(async () =>
		jsonResponse({ error: "email already registered" }, 409, { "x-request-id": "req-42" }),
	);

	await assert.rejects(
		() => client.register("user@example.com", "Str0ng!Passw0rd"),
		(error) => {
			assert.ok(error instanceof ApiError);
			assert.equal(error.status, 409);
			assert.equal(error.message, "email already registered");
			assert.equal(error.requestId, "req-42");
			assert.match(error.toString(), /req-42/);
			return true;
		},
	);
});

test("abort signals reach the request", async () => {
	const client = newClient(
		async (_url, init) =>
			new Promise((_resolve, reject) => {
				init.signal.addEventListener("abort", () => reject(init.signal.reason ?? new Error("aborted")));
			}),
	);

	const controller = new AbortController();
	const pending = client.register("user@example.com", "Str0ng!Passw0rd", { signal: controller.signal });
	controller.abort(new Error("cancelled"));

	await assert.rejects(() => pending, /cancelled/);
});

test("OIDC discovery, authorize URL and code exchange", async () => {
	const requests = [];
	const client = newClient(async (url, init) => {
		requests.push({ url, init });
		if (url.includes(".well-known")) {
			return jsonResponse({
				issuer: "http://auth.test/oidc/app",
				authorization_endpoint: "http://auth.test/oidc/authorize",
				token_endpoint: "http://auth.test/oidc/token",
				userinfo_endpoint: "http://auth.test/oidc/userinfo",
				jwks_uri: "http://auth.test/oidc/jwks",
			});
		}
		if (url.endsWith("/oidc/token")) {
			return jsonResponse({ access_token: "oidc-access", token_type: "Bearer", expires_in: 3600 });
		}
		if (url.endsWith("/oidc/userinfo")) {
			return jsonResponse({ sub: "u1", email: "user@example.com" });
		}
		throw new Error(`unexpected url ${url}`);
	});

	const config = await client.oidcDiscovery();
	assert.equal(requests[0].init.headers.get("X-App-ID"), null, "OIDC discovery must skip X-App-ID");

	const pkce = await generatePkce();
	const url = client.authorizationUrl(config, {
		clientId: "client-1",
		redirectUri: "https://app.example.com/cb",
		state: "state-1",
		nonce: "nonce-1",
		codeChallenge: pkce.challenge,
	});
	const parsed = new URL(url);
	assert.equal(parsed.searchParams.get("response_type"), "code");
	assert.equal(parsed.searchParams.get("scope"), "openid profile email");
	assert.equal(parsed.searchParams.get("code_challenge_method"), "S256");
	assert.equal(parsed.searchParams.get("code_challenge"), pkce.challenge);
	assert.equal(parsed.searchParams.get("state"), "state-1");

	const tokens = await client.exchangeCode(config, {
		code: "code-1",
		redirectUri: "https://app.example.com/cb",
		clientId: "client-1",
		codeVerifier: pkce.verifier,
	});
	assert.equal(tokens.access_token, "oidc-access");

	const tokenRequest = requests.find((request) => request.url.endsWith("/oidc/token"));
	assert.match(tokenRequest.init.body.toString(), /grant_type=authorization_code/);
	assert.match(tokenRequest.init.body.toString(), new RegExp(`code_verifier=${pkce.verifier}`));

	const claims = await client.userinfo(config, tokens.access_token);
	assert.equal(claims.email, "user@example.com");
});

test("JWKS is cached per key set URI", async () => {
	let fetches = 0;
	const client = newClient(async () => {
		fetches += 1;
		return jsonResponse({ keys: [{ kty: "RSA", kid: "k1", n: "abc", e: "AQAB" }] });
	});

	const config = { jwks_uri: "http://auth.test/oidc/jwks" };
	const first = await client.jwks(config);
	const second = await client.jwks(config);

	assert.equal(first.length, 1);
	assert.equal(second.length, 1);
	assert.equal(fetches, 1, "the second call must be served from the cache");
});

// ---------------------------------------------------------------------------
// ID token verification
// ---------------------------------------------------------------------------

const ID_TOKEN_ISSUER = "https://auth.test";
const ID_TOKEN_JWKS_URI = "http://auth.test/oidc/jwks";

function rsaTestKey() {
	const { publicKey, privateKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
	const jwk = publicKey.export({ format: "jwk" });
	return { privateKey, jwk };
}

function jwksEntry(kid, jwk) {
	return { kty: "RSA", kid, alg: "RS256", use: "sig", n: jwk.n, e: jwk.e };
}

function signIdToken(privateKey, kid, claims) {
	const header = Buffer.from(JSON.stringify({ alg: "RS256", kid, typ: "JWT" })).toString("base64url");
	const payload = Buffer.from(JSON.stringify(claims)).toString("base64url");
	const signer = createSign("RSA-SHA256");
	signer.update(`${header}.${payload}`);
	signer.end();
	return `${header}.${payload}.${signer.sign(privateKey).toString("base64url")}`;
}

function idTokenClaims(overrides = {}) {
	const now = Math.floor(Date.now() / 1000);
	return {
		iss: ID_TOKEN_ISSUER,
		sub: "user-1",
		aud: "client-1",
		exp: now + 300,
		iat: now - 60,
		nonce: "nonce-1",
		email: "user@example.com",
		email_verified: true,
		name: "User One",
		auth_time: now - 120,
		...overrides,
	};
}

function idTokenConfig() {
	return { issuer: ID_TOKEN_ISSUER, jwks_uri: ID_TOKEN_JWKS_URI };
}

test("verifyIdToken accepts a valid RS256 token", async () => {
	const key = rsaTestKey();
	const client = newClient(async () => jsonResponse({ keys: [jwksEntry("k1", key.jwk)] }));
	const token = signIdToken(key.privateKey, "k1", idTokenClaims());

	const claims = await client.verifyIdToken(idTokenConfig(), token, { clientId: "client-1", nonce: "nonce-1" });

	assert.equal(claims.sub, "user-1");
	assert.equal(claims.email, "user@example.com");
	assert.equal(claims.email_verified, true);
	assert.deepEqual(claims.aud, ["client-1"]);
});

test("verifyIdToken accepts an audience array", async () => {
	const key = rsaTestKey();
	const client = newClient(async () => jsonResponse({ keys: [jwksEntry("k1", key.jwk)] }));
	const token = signIdToken(key.privateKey, "k1", idTokenClaims({ aud: ["other-client", "client-1"], nonce: undefined }));

	const claims = await client.verifyIdToken(idTokenConfig(), token, { clientId: "client-1" });
	assert.deepEqual(claims.aud, ["other-client", "client-1"]);
});

test("verifyIdToken rejects tokens with the wrong signature, issuer, audience, nonce or expiry", async () => {
	const key = rsaTestKey();
	const otherKey = rsaTestKey();
	const client = newClient(async () => jsonResponse({ keys: [jwksEntry("k1", key.jwk)] }));
	const now = Math.floor(Date.now() / 1000);

	const cases = [
		{ name: "signature", code: "signature", token: signIdToken(otherKey.privateKey, "k1", idTokenClaims()), options: { clientId: "client-1" } },
		{ name: "issuer", code: "issuer", token: signIdToken(key.privateKey, "k1", idTokenClaims({ iss: "https://evil.test" })), options: { clientId: "client-1" } },
		{ name: "audience", code: "audience", token: signIdToken(key.privateKey, "k1", idTokenClaims({ aud: ["someone-else"] })), options: { clientId: "client-1" } },
		{ name: "nonce", code: "nonce", token: signIdToken(key.privateKey, "k1", idTokenClaims()), options: { clientId: "client-1", nonce: "other" } },
		{ name: "expired", code: "expired", token: signIdToken(key.privateKey, "k1", idTokenClaims({ exp: now - 120 })), options: { clientId: "client-1" } },
		{ name: "future iat", code: "not_yet_valid", token: signIdToken(key.privateKey, "k1", idTokenClaims({ iat: now + 600 })), options: { clientId: "client-1" } },
	];

	for (const testCase of cases) {
		await assert.rejects(
			() => client.verifyIdToken(idTokenConfig(), testCase.token, testCase.options),
			(error) => error instanceof IdTokenError && error.code === testCase.code,
			`expected ${testCase.code}`,
		);
	}
});

test("verifyIdToken applies the default leeway and a custom leeway", async () => {
	const key = rsaTestKey();
	const client = newClient(async () => jsonResponse({ keys: [jwksEntry("k1", key.jwk)] }));
	const now = Math.floor(Date.now() / 1000);
	const token = signIdToken(key.privateKey, "k1", idTokenClaims({ exp: now - 10 }));

	// Default 30 s leeway accepts a 10 s old expiry.
	const claims = await client.verifyIdToken(idTokenConfig(), token, { clientId: "client-1" });
	assert.equal(claims.sub, "user-1");

	await assert.rejects(
		() => client.verifyIdToken(idTokenConfig(), token, { clientId: "client-1", leewaySeconds: 1 }),
		(error) => error instanceof IdTokenError && error.code === "expired",
	);
});

test("verifyIdToken refetches the JWKS once for an unknown kid", async () => {
	const first = rsaTestKey();
	const rotated = rsaTestKey();
	let fetches = 0;

	const client = newClient(async () => {
		fetches += 1;
		const keys = [jwksEntry("k1", first.jwk)];
		if (fetches >= 2) {
			keys.push(jwksEntry("k2", rotated.jwk));
		}
		return jsonResponse({ keys });
	});

	const token = signIdToken(rotated.privateKey, "k2", idTokenClaims());
	const claims = await client.verifyIdToken(idTokenConfig(), token, { clientId: "client-1" });
	assert.equal(claims.sub, "user-1");
	assert.equal(fetches, 2, "initial fetch + one refetch for the rotated kid");

	// The refreshed set is cached.
	await client.verifyIdToken(idTokenConfig(), token, { clientId: "client-1" });
	assert.equal(fetches, 2, "a cached verification must not fetch again");

	const missing = signIdToken(rotated.privateKey, "unknown-kid", idTokenClaims());
	await assert.rejects(
		() => client.verifyIdToken(idTokenConfig(), missing, { clientId: "client-1" }),
		(error) => error instanceof IdTokenError && error.code === "key_not_found",
	);
	assert.equal(fetches, 3, "an absent kid triggers exactly one refetch");
});

test("verifyIdToken rejects unsupported algorithms and malformed tokens", async () => {
	const key = rsaTestKey();
	const client = newClient(async () => jsonResponse({ keys: [jwksEntry("k1", key.jwk)] }));

	await assert.rejects(() => client.verifyIdToken(idTokenConfig(), "not-a-jwt", { clientId: "client-1" }), (error) => error instanceof IdTokenError && error.code === "malformed");

	const header = Buffer.from(JSON.stringify({ alg: "none", kid: "k1" })).toString("base64url");
	const payload = Buffer.from(JSON.stringify(idTokenClaims())).toString("base64url");
	await assert.rejects(
		() => client.verifyIdToken(idTokenConfig(), `${header}.${payload}.sig`, { clientId: "client-1" }),
		(error) => error instanceof IdTokenError && error.code === "malformed",
	);
});
