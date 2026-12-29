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
	const client = new AuthClient({ baseUrl: "http://auth.test", appId: APP_ID, fetch: fetchImpl });
	client.setTokens({ accessToken: "access-1", refreshToken: "refresh-1" });
	return client;
}

test("disableTwoFactor requires and sends a verification code", async () => {
	let seen;
	const client = authenticatedClient(async (url, init) => {
		seen = { url: url.toString(), body: JSON.parse(init.body) };
		return jsonResponse({ message: "disabled" });
	});

	await assert.rejects(() => client.disableTwoFactor(), /verification code/);
	await client.disableTwoFactor("123456");
	assert.equal(seen.url, "http://auth.test/2fa/disable");
	assert.deepEqual(seen.body, { code: "123456" });
});

test("recovery-code and alternate 2FA enablement methods", async () => {
	const calls = [];
	const client = authenticatedClient(async (url, init) => {
		const key = `${init.method} ${url}`;
		calls.push(key);
		if (url.toString().endsWith("/2fa/recovery-codes")) {
			return jsonResponse({ recovery_codes: ["new-1", "new-2"] });
		}
		return jsonResponse({ recovery_codes: ["code-1"] });
	});

	assert.deepEqual(await client.generateRecoveryCodes("654321"), ["new-1", "new-2"]);
	assert.deepEqual(await client.enableEmail2FA(), ["code-1"]);
	assert.deepEqual(await client.enableSMS2FA(), ["code-1"]);
	assert.deepEqual(await client.enableBackupEmail2FA(), ["code-1"]);
	assert.deepEqual(calls, [
		"POST http://auth.test/2fa/recovery-codes",
		"POST http://auth.test/2fa/email/enable",
		"POST http://auth.test/2fa/sms/enable",
		"POST http://auth.test/2fa/backup-email/enable",
	]);
});

test("backup email flow does not emit a bearer on the public verify link", async () => {
	let verifySeen;
	const client = authenticatedClient(async (url, init) => {
		if (url.toString().includes("/2fa/backup-email/verify")) {
			verifySeen = { url: url.toString(), auth: init.headers.get("Authorization") };
			return jsonResponse({ message: "verified" });
		}
		if (url.toString().endsWith("/2fa/backup-email/status")) {
			return jsonResponse({ backup_email: "backup@example.com", verified: true });
		}
		return jsonResponse({ message: "ok" });
	});

	await client.addBackupEmail("backup@example.com");
	await client.verifyBackupEmail("verify-token");
	assert.equal(verifySeen.url, "http://auth.test/2fa/backup-email/verify?token=verify-token");
	assert.equal(verifySeen.auth, null);
	await client.removeBackupEmail();
	await client.disableBackupEmail2FA();
	const status = await client.backupEmailStatus();
	assert.equal(status.backup_email, "backup@example.com");
	assert.equal(status.verified, true);
});

test("phone and trusted-device flows", async () => {
	const calls = [];
	const client = authenticatedClient(async (url, init) => {
		calls.push(`${init.method} ${url}`);
		if (url.toString().endsWith("/phone/status")) {
			return jsonResponse({ phone_number: "+12125551234", verified: true });
		}
		if (url.toString().endsWith("/2fa/trusted-devices") && init.method === "GET") {
			return jsonResponse({ devices: [{ id: "device-1", name: "Laptop" }] });
		}
		return jsonResponse({ message: "ok" });
	});

	await client.addPhone("+12125551234");
	await client.verifyPhone("123456");
	const status = await client.phoneStatus();
	assert.equal(status.phone_number, "+12125551234");
	await client.removePhone();

	const devices = await client.trustedDevices();
	assert.equal(devices[0].name, "Laptop");
	await client.revokeTrustedDevice("device-1");
	await client.revokeAllTrustedDevices();
	await assert.rejects(() => client.revokeTrustedDevice(""), /trusted device ID/);

	assert.deepEqual(calls.slice(0, 4), [
		"POST http://auth.test/phone",
		"POST http://auth.test/phone/verify",
		"GET http://auth.test/phone/status",
		"DELETE http://auth.test/phone",
	]);
});
