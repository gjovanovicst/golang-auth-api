import { ApiError, AuthClient, WebStorageTokenStorage } from "../../dist/esm/index.js";

const output = document.querySelector("#output");
const client = new AuthClient({
	baseUrl: document.querySelector("#baseUrl").value,
	appId: document.querySelector("#appId").value,
	// localStorage keeps the session across reloads; use MemoryTokenStorage to avoid it.
	storage: new WebStorageTokenStorage(localStorage),
});

function show(value) {
	output.textContent = typeof value === "string" ? value : JSON.stringify(value, null, 2);
}

function showError(error) {
	show(error instanceof ApiError ? `${error.status}: ${error.message}` : String(error));
}

document.querySelector("#login").addEventListener("click", async () => {
	try {
		const result = await client.login(
			document.querySelector("#email").value,
			document.querySelector("#password").value,
		);

		if (result.challenge) {
			const code = prompt(`2FA code (${result.challenge.method}):`);
			if (!code) return;
			await client.verify2FALogin(result.challenge.tempToken, code);
			show("Logged in with 2FA.");
			return;
		}

		show("Logged in.");
	} catch (error) {
		showError(error);
	}
});

document.querySelector("#profile").addEventListener("click", async () => {
	try {
		show(await client.profile());
	} catch (error) {
		showError(error);
	}
});

document.querySelector("#logout").addEventListener("click", async () => {
	try {
		await client.logout();
		show("Logged out; the token store is empty.");
	} catch (error) {
		showError(error);
	}
});
