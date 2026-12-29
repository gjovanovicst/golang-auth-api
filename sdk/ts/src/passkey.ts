/** Browser-only WebAuthn/passkey helpers. No credential private key ever leaves the browser. */

export type SupportedSocialProvider = "google" | "facebook" | "github";

export interface WebAuthnLike {
	get(options: PublicKeyCredentialRequestOptions): Promise<Credential | null>;
	create(options: PublicKeyCredentialCreationOptions): Promise<Credential | null>;
}

function base64UrlToBytes(value: string): Uint8Array<ArrayBuffer> {
	const base64 = value.replace(/-/g, "+").replace(/_/g, "/");
	const padded = base64 + "=".repeat((4 - (base64.length % 4)) % 4);
	const binary = atob(padded);
	const bytes = new Uint8Array(binary.length);
	for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
	return bytes;
}

function bytesToBase64Url(value: ArrayBuffer | ArrayBufferView): string {
	const bytes =
		value instanceof ArrayBuffer
			? new Uint8Array(value)
			: new Uint8Array(value.buffer, value.byteOffset, value.byteLength);
	let binary = "";
	for (const byte of bytes) binary += String.fromCharCode(byte);
	return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function currentOptions(options: Record<string, unknown>): Record<string, unknown> {
	const publicKey = options.publicKey;
	if (!publicKey || typeof publicKey !== "object") {
		throw new Error("auth client: WebAuthn options are missing publicKey");
	}
	return { ...(publicKey as Record<string, unknown>) };
}

function credentialDescriptors(value: unknown): Array<Record<string, unknown>> | undefined {
	if (!Array.isArray(value)) return undefined;
	return value.map((item) => {
		const descriptor = { ...(item as Record<string, unknown>) };
		if (typeof descriptor.id === "string") descriptor.id = base64UrlToBytes(descriptor.id);
		return descriptor;
	});
}

/** Convert server JSON request options to the browser's BufferSource form. */
export function preparePasskeyRequestOptions(options: Record<string, unknown>): PublicKeyCredentialRequestOptions {
	const publicKey = currentOptions(options);
	if (typeof publicKey.challenge !== "string") {
		throw new Error("auth client: WebAuthn challenge is missing");
	}
	publicKey.challenge = base64UrlToBytes(publicKey.challenge);
	const allowCredentials = credentialDescriptors(publicKey.allowCredentials);
	if (allowCredentials) publicKey.allowCredentials = allowCredentials;
	return { publicKey } as unknown as PublicKeyCredentialRequestOptions;
}

/** Convert server JSON creation options to the browser's BufferSource form. */
export function preparePasskeyRegistrationOptions(
	options: Record<string, unknown>,
): PublicKeyCredentialCreationOptions {
	const publicKey = currentOptions(options);
	if (typeof publicKey.challenge !== "string") {
		throw new Error("auth client: WebAuthn challenge is missing");
	}
	publicKey.challenge = base64UrlToBytes(publicKey.challenge);
	const user = publicKey.user;
	if (user && typeof user === "object") {
		const copy = { ...(user as Record<string, unknown>) };
		if (typeof copy.id === "string") copy.id = base64UrlToBytes(copy.id);
		publicKey.user = copy;
	}
	const excludeCredentials = credentialDescriptors(publicKey.excludeCredentials);
	if (excludeCredentials) publicKey.excludeCredentials = excludeCredentials;
	return { publicKey } as unknown as PublicKeyCredentialCreationOptions;
}

/** Serialize a browser assertion into the JSON shape the API accepts. */
export function passkeyAssertionToJSON(credential: PublicKeyCredential): Record<string, unknown> {
	const response = credential.response as AuthenticatorAssertionResponse;
	const payload: Record<string, unknown> = {
		id: credential.id,
		rawId: bytesToBase64Url(credential.rawId),
		type: credential.type,
		response: {
			authenticatorData: bytesToBase64Url(response.authenticatorData),
			clientDataJSON: bytesToBase64Url(response.clientDataJSON),
			signature: bytesToBase64Url(response.signature),
		},
	};
	if (response.userHandle) {
		(payload.response as Record<string, unknown>).userHandle = bytesToBase64Url(response.userHandle);
	}
	return payload;
}

/** Serialize a browser attestation into the JSON shape the API accepts. */
export function passkeyAttestationToJSON(credential: PublicKeyCredential): Record<string, unknown> {
	const response = credential.response as AuthenticatorAttestationResponse;
	const payload: Record<string, unknown> = {
		id: credential.id,
		rawId: bytesToBase64Url(credential.rawId),
		type: credential.type,
		response: {
			attestationObject: bytesToBase64Url(response.attestationObject),
			clientDataJSON: bytesToBase64Url(response.clientDataJSON),
		},
	};
	if (typeof response.getTransports === "function") {
		(payload.response as Record<string, unknown>).transports = response.getTransports();
	}
	return payload;
}

/** Return the browser's CredentialsContainer or throw when WebAuthn is unavailable. */
export function browserCredentials(): WebAuthnLike {
	const navigatorLike = (globalThis as { navigator?: { credentials?: WebAuthnLike } }).navigator;
	if (!navigatorLike?.credentials) {
		throw new Error("auth client: WebAuthn/navigator.credentials is not available in this runtime");
	}
	return navigatorLike.credentials;
}
