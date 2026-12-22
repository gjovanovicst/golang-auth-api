import type { JWK, OIDCConfiguration } from "./types.js";

/** Reasons an ID token can be rejected. */
export type IdTokenErrorCode =
	| "malformed"
	| "signature"
	| "issuer"
	| "audience"
	| "nonce"
	| "expired"
	| "not_yet_valid"
	| "key_not_found";

/** Thrown by AuthClient.verifyIdToken; branch on `code`, not on the message. */
export class IdTokenError extends Error {
	readonly code: IdTokenErrorCode;

	constructor(code: IdTokenErrorCode, message: string) {
		super(message);
		this.name = "IdTokenError";
		this.code = code;
	}
}

export interface VerifyIdTokenOptions {
	/** Expected audience; required. */
	clientId: string;
	/** When set, must equal the token's nonce claim. */
	nonce?: string;
	/** Clock skew allowance for exp/iat/nbf, in seconds. Defaults to 30. */
	leewaySeconds?: number;
}

export interface IDTokenClaims {
	sub: string;
	iss: string;
	aud: string[];
	exp: number;
	iat?: number;
	nbf?: number;
	nonce?: string;
	email?: string;
	email_verified?: boolean;
	name?: string;
	auth_time?: number;
	[key: string]: unknown;
}

export interface ParsedIdToken {
	header: { alg?: string; kid?: string; typ?: string };
	payload: Record<string, unknown>;
	signingInput: string;
	signature: Uint8Array;
}

const DEFAULT_LEEWAY_SECONDS = 30;
const MAX_TOKEN_LENGTH = 16 * 1024;

function base64UrlToBytes(value: string): Uint8Array {
	const normalized = value.replace(/-/g, "+").replace(/_/g, "/");
	const padded = normalized + "=".repeat((4 - (normalized.length % 4)) % 4);
	let binary: string;
	try {
		binary = atob(padded);
	} catch {
		throw new IdTokenError("malformed", "segment is not valid base64url");
	}
	const bytes = new Uint8Array(binary.length);
	for (let i = 0; i < binary.length; i += 1) {
		bytes[i] = binary.charCodeAt(i);
	}
	return bytes;
}

function decodeJsonSegment(segment: string): unknown {
	try {
		return JSON.parse(new TextDecoder().decode(base64UrlToBytes(segment)));
	} catch (error) {
		if (error instanceof IdTokenError) {
			throw error;
		}
		throw new IdTokenError("malformed", "segment is not valid JSON");
	}
}

/** Splits and decodes a JWT without trusting it. Header and payload must be JSON objects. */
export function parseIdToken(rawToken: string): ParsedIdToken {
	if (typeof rawToken !== "string" || rawToken.length === 0 || rawToken.length > MAX_TOKEN_LENGTH) {
		throw new IdTokenError("malformed", "token length is out of range");
	}
	const parts = rawToken.split(".");
	if (parts.length !== 3 || !parts[0] || !parts[1] || !parts[2]) {
		throw new IdTokenError("malformed", "expected three dot-separated parts");
	}

	const header = decodeJsonSegment(parts[0]);
	const payload = decodeJsonSegment(parts[1]);
	if (typeof header !== "object" || header === null || Array.isArray(header)) {
		throw new IdTokenError("malformed", "header is not a JSON object");
	}
	if (typeof payload !== "object" || payload === null || Array.isArray(payload)) {
		throw new IdTokenError("malformed", "payload is not a JSON object");
	}

	return {
		header: header as ParsedIdToken["header"],
		payload: payload as Record<string, unknown>,
		signingInput: `${parts[0]}.${parts[1]}`,
		signature: base64UrlToBytes(parts[2]),
	};
}

/** Verifies the RS256 signature with Web Crypto. Returns false for an unusable key or a bad signature. */
export async function verifyIdTokenSignature(parsed: ParsedIdToken, jwk: JWK): Promise<boolean> {
	if (jwk.kty !== "RSA" || !jwk.n || !jwk.e) {
		return false;
	}
	const key = await crypto.subtle.importKey(
		"jwk",
		{ kty: "RSA", n: jwk.n, e: jwk.e, alg: "RS256", ext: true },
		{ name: "RSASSA-PKCS1-v1_5", hash: "SHA-256" },
		false,
		["verify"],
	);
	return crypto.subtle.verify(
		"RSASSA-PKCS1-v1_5",
		key,
		parsed.signature as unknown as BufferSource,
		new TextEncoder().encode(parsed.signingInput),
	);
}

function stringArray(value: unknown): string[] | null {
	if (typeof value === "string") {
		return [value];
	}
	if (Array.isArray(value) && value.every((item) => typeof item === "string")) {
		return value as string[];
	}
	return null;
}

function finiteNumber(value: unknown): number | null {
	return typeof value === "number" && Number.isFinite(value) ? value : null;
}

/**
 * Applies the OpenID Connect Core §3.1.3.7 relying-party checks after the signature.
 * `nowMs` is injectable for tests.
 */
export function validateIdTokenClaims(
	payload: Record<string, unknown>,
	config: Pick<OIDCConfiguration, "issuer">,
	options: VerifyIdTokenOptions,
	nowMs: number = Date.now(),
): IDTokenClaims {
	if (!options.clientId || options.clientId.trim() === "") {
		throw new IdTokenError("malformed", "options.clientId is required");
	}
	const subject = payload.sub;
	if (typeof subject !== "string" || subject === "") {
		throw new IdTokenError("malformed", "token has no sub claim");
	}

	const issuer = payload.iss;
	if (!config.issuer) {
		throw new IdTokenError("issuer", "configuration has no issuer");
	}
	if (issuer !== config.issuer) {
		throw new IdTokenError("issuer", `token issuer does not match the expected issuer`);
	}

	const audience = stringArray(payload.aud);
	if (!audience || !audience.includes(options.clientId)) {
		throw new IdTokenError("audience", `token audience does not include ${options.clientId}`);
	}
	if (options.nonce && payload.nonce !== options.nonce) {
		throw new IdTokenError("nonce", "token nonce does not match");
	}

	const exp = finiteNumber(payload.exp);
	if (exp === null) {
		throw new IdTokenError("malformed", "token has no exp claim");
	}
	const leewayMs = (options.leewaySeconds ?? DEFAULT_LEEWAY_SECONDS) * 1000;
	if (nowMs > exp * 1000 + leewayMs) {
		throw new IdTokenError("expired", "token has expired");
	}
	const iat = finiteNumber(payload.iat);
	if (iat !== null && nowMs + leewayMs < iat * 1000) {
		throw new IdTokenError("not_yet_valid", "token was issued in the future");
	}
	const nbf = finiteNumber(payload.nbf);
	if (nbf !== null && nowMs + leewayMs < nbf * 1000) {
		throw new IdTokenError("not_yet_valid", "token is not valid yet");
	}

	return {
		...payload,
		sub: subject,
		iss: issuer as string,
		aud: audience,
		exp,
	} as IDTokenClaims;
}
