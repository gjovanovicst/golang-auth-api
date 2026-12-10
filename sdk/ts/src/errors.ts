/** Error type thrown for every non-2xx response (and for transport failures, wrapped). */
export class ApiError extends Error {
	readonly status: number;
	readonly requestId?: string;
	readonly body?: unknown;

	constructor(status: number, message: string, options: { requestId?: string; body?: unknown } = {}) {
		super(message);
		this.name = "ApiError";
		this.status = status;
		this.requestId = options.requestId;
		this.body = options.body;
	}

	/** True when err is an ApiError with the given HTTP status. */
	static isStatus(err: unknown, status: number): err is ApiError {
		return err instanceof ApiError && err.status === status;
	}

	/** Concise, log-friendly representation including the request id when present. */
	toString(): string {
		const suffix = this.requestId ? ` (request ${this.requestId})` : "";
		return `ApiError ${this.status}: ${this.message}${suffix}`;
	}
}
