/** Webhook HMAC-SHA256 helpers built on Web Crypto (browser, Node 20+, Deno). */

export const WEBHOOK_SIGNATURE_HEADER = "X-Webhook-Signature";
export const WEBHOOK_SIGNATURE_PREFIX = "sha256=";

export type WebhookPayload = string | Uint8Array;

function payloadBytes(payload: WebhookPayload): Uint8Array<ArrayBuffer> {
	if (typeof payload === "string") return new TextEncoder().encode(payload);
	const copy = new Uint8Array(payload.length);
	copy.set(payload);
	return copy;
}

function toHex(bytes: Uint8Array): string {
	let out = "";
	for (const byte of bytes) out += byte.toString(16).padStart(2, "0");
	return out;
}

function fromHex(value: string): Uint8Array | null {
	if (value.length % 2 !== 0 || !/^[0-9a-fA-F]*$/.test(value)) return null;
	const out = new Uint8Array(value.length / 2);
	for (let i = 0; i < out.length; i++) {
		out[i] = Number.parseInt(value.slice(i * 2, i * 2 + 2), 16);
	}
	return out;
}

function constantTimeEqual(a: Uint8Array, b: Uint8Array): boolean {
	if (a.length !== b.length) return false;
	let diff = 0;
	for (let i = 0; i < a.length; i++) diff |= (a[i] ?? 0) ^ (b[i] ?? 0);
	return diff === 0;
}

/** Returns the signature value in the same format the server sends. */
export async function signWebhookPayload(secret: string, payload: WebhookPayload): Promise<string> {
	const key = await globalThis.crypto.subtle.importKey(
		"raw",
		new TextEncoder().encode(secret),
		{ name: "HMAC", hash: "SHA-256" },
		false,
		["sign"],
	);
	const signature = await globalThis.crypto.subtle.sign("HMAC", key, payloadBytes(payload));
	return WEBHOOK_SIGNATURE_PREFIX + toHex(new Uint8Array(signature));
}

/**
 * Checks X-Webhook-Signature against the raw request body. Pass the raw bytes before JSON
 * parsing; the digest hex may be upper or lower case.
 */
export async function verifyWebhookSignature(
	secret: string,
	payload: WebhookPayload,
	signature: string,
): Promise<boolean> {
	if (!secret || !signature.startsWith(WEBHOOK_SIGNATURE_PREFIX)) return false;
	const supplied = fromHex(signature.slice(WEBHOOK_SIGNATURE_PREFIX.length));
	if (!supplied) return false;
	const key = await globalThis.crypto.subtle.importKey(
		"raw",
		new TextEncoder().encode(secret),
		{ name: "HMAC", hash: "SHA-256" },
		false,
		["sign"],
	);
	const expected = new Uint8Array(
		await globalThis.crypto.subtle.sign("HMAC", key, payloadBytes(payload)),
	);
	return constantTimeEqual(supplied, expected);
}
