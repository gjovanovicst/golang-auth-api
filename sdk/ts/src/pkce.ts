/** PKCE (RFC 7636) and state helpers built on Web Crypto. */

export interface PkceChallenge {
	verifier: string;
	challenge: string;
}

function base64Url(bytes: Uint8Array): string {
	let binary = "";
	for (const byte of bytes) {
		binary += String.fromCharCode(byte);
	}
	return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function randomBytes(length: number): Uint8Array {
	const bytes = new Uint8Array(length);
	globalThis.crypto.getRandomValues(bytes);
	return bytes;
}

/** Returns a verifier and its S256 challenge for the authorization request. */
export async function generatePkce(): Promise<PkceChallenge> {
	const verifier = base64Url(randomBytes(32));
	const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier));
	return { verifier, challenge: base64Url(new Uint8Array(digest)) };
}

/** Returns a random value for the OAuth `state` parameter. */
export function randomState(): string {
	return base64Url(randomBytes(32));
}
