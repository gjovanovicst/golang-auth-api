import type { Tokens } from "./types.js";

/** Where the client keeps the token pair. Implement it to persist tokens anywhere. */
export interface TokenStorage {
	load(): Tokens | null;
	save(tokens: Tokens): void;
	clear(): void;
}

/** In-memory storage: the default, and the right choice for servers and tests. */
export class MemoryTokenStorage implements TokenStorage {
	private tokens: Tokens | null = null;

	load(): Tokens | null {
		return this.tokens;
	}

	save(tokens: Tokens): void {
		this.tokens = tokens;
	}

	clear(): void {
		this.tokens = null;
	}
}

/**
 * Storage backed by `localStorage` (or anything with the same shape). Tokens in
 * localStorage are readable by any script on the origin, so prefer a memory store plus a
 * BFF, or a cookie-based session, when XSS is a concern.
 */
export class WebStorageTokenStorage implements TokenStorage {
	private readonly storage: Storage;
	private readonly key: string;

	constructor(storage: Storage, key = "auth-api.tokens") {
		this.storage = storage;
		this.key = key;
	}

	load(): Tokens | null {
		const raw = this.storage.getItem(this.key);
		if (!raw) {
			return null;
		}
		try {
			const parsed = JSON.parse(raw) as Tokens;
			if (typeof parsed.accessToken === "string") {
				return parsed;
			}
		} catch {
			// Corrupt entry: treat it as signed out.
		}
		return null;
	}

	save(tokens: Tokens): void {
		this.storage.setItem(this.key, JSON.stringify(tokens));
	}

	clear(): void {
		this.storage.removeItem(this.key);
	}
}
