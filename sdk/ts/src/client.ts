import { ApiError } from "./errors.js";
import {
	IdTokenError,
	parseIdToken,
	validateIdTokenClaims,
	verifyIdTokenSignature,
	type IDTokenClaims,
	type VerifyIdTokenOptions,
} from "./idtoken.js";
import { MemoryTokenStorage, type TokenStorage } from "./storage.js";
import {
	browserCredentials,
	passkeyAssertionToJSON,
	passkeyAttestationToJSON,
	preparePasskeyRegistrationOptions,
	preparePasskeyRequestOptions,
	type SupportedSocialProvider,
	type WebAuthnLike,
} from "./passkey.js";
import type {
	ActivityLog,
	ActivityLogExportJSON,
	ActivityLogExportQuery,
	ActivityLogExportResult,
	ActivityLogPage,
	ActivityLogQuery,
	AuthorizationRequest,
	BackupEmailStatus,
	ExchangeCodeParams,
	FetchLike,
	JWK,
	LoginResult,
	OIDCConfiguration,
	OIDCTokens,
	Passkey,
	PhoneStatus,
	ProfileUpdate,
	RequestOptions,
	Session,
	SocialAccount,
	SSOProviderList,
	TOTPSetup,
	Tokens,
	TrustedDevice,
	TwoFAChallenge,
	User,
} from "./types.js";

const DEFAULT_TIMEOUT_MS = 30_000;
const DEFAULT_RETRIES = 2;
const JWKS_TTL_MS = 5 * 60 * 1000;

function findRsaKey(keys: JWK[], kid: string | undefined): JWK | undefined {
	return keys.find((key) => key.kty === "RSA" && (!kid || key.kid === kid));
}

export interface AuthClientOptions {
	/** API origin, for example http://localhost:8080 */
	baseUrl: string;
	/** Value sent as X-App-ID on every API request. */
	appId: string;
	/** Custom fetch (proxies, tests, runtimes without global fetch). */
	fetch?: FetchLike;
	/** Token storage; defaults to memory. */
	storage?: TokenStorage;
	/** Per-request timeout in milliseconds. */
	timeoutMs?: number;
	/** Retries for idempotent GETs on 429/5xx; defaults to 2. */
	retries?: number;
	/** User-Agent header, where the runtime allows setting it. */
	userAgent?: string;
}

interface InternalInit extends RequestInit {
	token?: string;
	skipAppId?: boolean;
	idempotent?: boolean;
	absoluteUrl?: string;
}

interface TokenResponse {
	access_token: string;
	refresh_token: string;
}

/** Client for one Auth API deployment and one application. */
export class AuthClient {
	private readonly baseUrl: string;
	private readonly appId: string;
	private readonly fetchImpl: FetchLike;
	private readonly timeoutMs: number;
	private readonly retries: number;
	private readonly userAgent: string;
	private readonly jwksCache = new Map<string, { keys: JWK[]; fetchedAt: number }>();

	/** Token storage, exposed so callers can inspect or clear it. */
	readonly storage: TokenStorage;

	private refreshInFlight: Promise<Tokens> | null = null;

	constructor(options: AuthClientOptions) {
		let parsed: URL;
		try {
			parsed = new URL(options.baseUrl);
		} catch {
			throw new Error(`auth client: base URL must be absolute, got "${options.baseUrl}"`);
		}
		if (!parsed.protocol || !parsed.host) {
			throw new Error(`auth client: base URL must be absolute, got "${options.baseUrl}"`);
		}
		if (!options.appId) {
			throw new Error("auth client: appId is required");
		}

		this.baseUrl = options.baseUrl.replace(/\/+$/, "");
		this.appId = options.appId;
		this.fetchImpl = options.fetch ?? ((input, init) => fetch(input, init));
		this.timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
		this.retries = options.retries ?? DEFAULT_RETRIES;
		this.userAgent = options.userAgent ?? "auth-api-ts-client/0.2";
		this.storage = options.storage ?? new MemoryTokenStorage();
	}

	/** The stored token pair. */
	get tokens(): Tokens | null {
		return this.storage.load();
	}

	/** Replace the stored token pair (for example after an OIDC login). */
	setTokens(tokens: Tokens): void {
		this.storage.save(tokens);
	}

	/** Forget the stored tokens. */
	clearTokens(): void {
		this.storage.clear();
	}

	// ---------------------------------------------------------------------
	// Authentication
	// ---------------------------------------------------------------------

	async register(email: string, password: string, options: RequestOptions = {}): Promise<void> {
		await this.request<unknown>(
			"/register",
			{ method: "POST", body: JSON.stringify({ email, password }) },
			options,
		);
	}

	async verifyEmail(token: string, options: RequestOptions = {}): Promise<void> {
		await this.request<unknown>(
			`/verify-email?token=${encodeURIComponent(token)}`,
			{ method: "GET", idempotent: true },
			options,
		);
	}

	async resendVerification(email: string, options: RequestOptions = {}): Promise<void> {
		await this.request<unknown>(
			"/resend-verification",
			{ method: "POST", body: JSON.stringify({ email }) },
			options,
		);
	}

	async forgotPassword(email: string, options: RequestOptions = {}): Promise<void> {
		await this.request<unknown>(
			"/forgot-password",
			{ method: "POST", body: JSON.stringify({ email }) },
			options,
		);
	}

	async resetPassword(token: string, newPassword: string, options: RequestOptions = {}): Promise<void> {
		await this.request<unknown>(
			"/reset-password",
			{ method: "POST", body: JSON.stringify({ token, new_password: newPassword }) },
			options,
		);
	}

	/** Request a magic-link login email. The API answers success to avoid email enumeration. */
	async requestMagicLink(email: string, options: RequestOptions = {}): Promise<void> {
		await this.request<unknown>(
			"/magic-link/request",
			{ method: "POST", body: JSON.stringify({ email }) },
			options,
		);
	}

	/** Exchange a magic-link token for tokens and store them. */
	async verifyMagicLink(token: string, appId?: string, options: RequestOptions = {}): Promise<Tokens> {
		if (!token) throw new Error("auth client: magic-link token is required");
		const body: { token: string; app_id?: string } = { token };
		if (appId) body.app_id = appId;
		const { data } = await this.request<TokenResponse>(
			"/magic-link/verify",
			{ method: "POST", body: JSON.stringify(body) },
			options,
		);
		const tokens = toTokens(data);
		if (!tokens.accessToken) throw new Error("auth client: magic-link response carried no access token");
		this.storage.save(tokens);
		return tokens;
	}

	/** Log in. A 202 answer means the account has 2FA: use verify2FALogin. */
	async login(email: string, password: string, options: RequestOptions = {}): Promise<LoginResult> {
		const { status, data } = await this.request<
			TokenResponse & { requires_2fa?: boolean; temp_token?: string; method?: string; sms_recovery_available?: boolean }
		>("/login", { method: "POST", body: JSON.stringify({ email, password }) }, options);

		if (status === 202 || data.requires_2fa) {
			const challenge: TwoFAChallenge = {
				tempToken: data.temp_token ?? "",
				method: data.method ?? "",
				smsRecoveryAvailable: Boolean(data.sms_recovery_available),
			};
			return { challenge };
		}

		const tokens = toTokens(data);
		this.storage.save(tokens);
		return { tokens };
	}

	async verify2FALogin(tempToken: string, code: string, options: RequestOptions = {}): Promise<Tokens> {
		const { data } = await this.request<TokenResponse>(
			"/2fa/login-verify",
			{ method: "POST", body: JSON.stringify({ temp_token: tempToken, code }) },
			options,
		);
		const tokens = toTokens(data);
		this.storage.save(tokens);
		return tokens;
	}

	/** Rotate the token pair. Concurrent callers share one refresh request. */
	async refresh(options: RequestOptions = {}): Promise<Tokens> {
		if (!this.refreshInFlight) {
			this.refreshInFlight = this.performRefresh(options).finally(() => {
				this.refreshInFlight = null;
			});
		}
		return this.refreshInFlight;
	}

	async logout(options: RequestOptions = {}): Promise<void> {
		const current = this.storage.load();
		if (!current?.accessToken) {
			throw new Error("auth client: not logged in");
		}
		await this.authenticated<unknown>(
			"/logout",
			{
				method: "POST",
				body: JSON.stringify({ access_token: current.accessToken, refresh_token: current.refreshToken }),
			},
			options,
		);
		this.storage.clear();
	}

	async profile(options: RequestOptions = {}): Promise<User> {
		return this.authenticated<User>("/profile", { method: "GET", idempotent: true }, options);
	}

	async updateProfile(update: ProfileUpdate, options: RequestOptions = {}): Promise<User> {
		return this.authenticated<User>(
			"/profile",
			{ method: "PUT", body: JSON.stringify(update) },
			options,
		);
	}

	async updateEmail(email: string, password: string, options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>(
			"/profile/email",
			{ method: "PUT", body: JSON.stringify({ email, password }) },
			options,
		);
	}

	async updatePassword(currentPassword: string, newPassword: string, options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>(
			"/profile/password",
			{
				method: "PUT",
				body: JSON.stringify({
					current_password: currentPassword,
					new_password: newPassword,
				}),
			},
			options,
		);
	}

	async setPassword(newPassword: string, options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>(
			"/profile/set-password",
			{ method: "POST", body: JSON.stringify({ new_password: newPassword }) },
			options,
		);
	}

	async deleteAccount(password = "", options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>(
			"/profile",
			{ method: "DELETE", body: JSON.stringify({ password, confirm_deletion: true }) },
			options,
		);
		this.storage.clear();
	}

	async socialAccounts(options: RequestOptions = {}): Promise<SocialAccount[]> {
		const data = await this.authenticated<{ social_accounts?: SocialAccount[] }>(
			"/profile/social-accounts",
			{ method: "GET", idempotent: true },
			options,
		);
		return data.social_accounts ?? [];
	}

	async unlinkSocialAccount(id: string, options: RequestOptions = {}): Promise<void> {
		if (!id) throw new Error("auth client: social account ID is required");
		await this.authenticated<unknown>(
			`/profile/social-accounts/${encodeURIComponent(id)}`,
			{ method: "DELETE" },
			options,
		);
	}

	async sessions(options: RequestOptions = {}): Promise<Session[]> {
		const data = await this.authenticated<{ sessions?: Session[] }>(
			"/sessions",
			{ method: "GET", idempotent: true },
			options,
		);
		return data.sessions ?? [];
	}

	async revokeSession(id: string, options: RequestOptions = {}): Promise<void> {
		if (!id) throw new Error("auth client: session ID is required");
		await this.authenticated<unknown>(
			`/sessions/${encodeURIComponent(id)}`,
			{ method: "DELETE" },
			options,
		);
	}

	async revokeAllSessions(options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>("/sessions", { method: "DELETE" }, options);
	}

	// ---------------------------------------------------------------------
	// TOTP enrolment
	// ---------------------------------------------------------------------

	async generateTotp(options: RequestOptions = {}): Promise<TOTPSetup> {
		const data = await this.authenticated<{ secret: string; qr_code_url: string }>(
			"/2fa/generate",
			{ method: "POST" },
			options,
		);
		return { secret: data.secret, qrCodeUrl: data.qr_code_url };
	}

	async verifyTotpSetup(code: string, options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>(
			"/2fa/verify-setup",
			{ method: "POST", body: JSON.stringify({ code }) },
			options,
		);
	}

	async enableTwoFactor(options: RequestOptions = {}): Promise<string[]> {
		const data = await this.authenticated<{ recovery_codes: string[] }>(
			"/2fa/enable",
			{ method: "POST" },
			options,
		);
		return data.recovery_codes;
	}

	/**
	 * Disable 2FA. A current verification code is required by the API. The overload
	 * accepts the legacy options-only call so existing callers keep compiling.
	 */
	async disableTwoFactor(
		codeOrOptions: string | RequestOptions = {},
		maybeOptions: RequestOptions = {},
	): Promise<void> {
		let code = "";
		let options: RequestOptions;
		if (typeof codeOrOptions === "string") {
			code = codeOrOptions;
			options = maybeOptions;
		} else {
			options = codeOrOptions;
		}
		if (!code) throw new Error("auth client: current 2FA verification code is required");
		await this.authenticated<unknown>(
			"/2fa/disable",
			{ method: "POST", body: JSON.stringify({ code }) },
			options,
		);
	}

	async generateRecoveryCodes(code: string, options: RequestOptions = {}): Promise<string[]> {
		if (!code) throw new Error("auth client: 2FA verification code is required");
		const data = await this.authenticated<{ recovery_codes: string[] }>(
			"/2fa/recovery-codes",
			{ method: "POST", body: JSON.stringify({ code }) },
			options,
		);
		return data.recovery_codes ?? [];
	}

	private async enableTwoFactorWithRecoveryCodes(path: string, options: RequestOptions): Promise<string[]> {
		const data = await this.authenticated<{ recovery_codes: string[] }>(
			path,
			{ method: "POST" },
			options,
		);
		return data.recovery_codes ?? [];
	}

	async enableEmail2FA(options: RequestOptions = {}): Promise<string[]> {
		return this.enableTwoFactorWithRecoveryCodes("/2fa/email/enable", options);
	}

	async enableSMS2FA(options: RequestOptions = {}): Promise<string[]> {
		return this.enableTwoFactorWithRecoveryCodes("/2fa/sms/enable", options);
	}

	async enableBackupEmail2FA(options: RequestOptions = {}): Promise<string[]> {
		return this.enableTwoFactorWithRecoveryCodes("/2fa/backup-email/enable", options);
	}

	async disableBackupEmail2FA(options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>("/2fa/backup-email/disable", { method: "POST" }, options);
	}

	async addBackupEmail(email: string, options: RequestOptions = {}): Promise<void> {
		if (!email) throw new Error("auth client: backup email is required");
		await this.authenticated<unknown>(
			"/2fa/backup-email",
			{ method: "POST", body: JSON.stringify({ backup_email: email }) },
			options,
		);
	}

	async verifyBackupEmail(token: string, options: RequestOptions = {}): Promise<void> {
		if (!token) throw new Error("auth client: backup email verification token is required");
		await this.request<unknown>(
			`/2fa/backup-email/verify?token=${encodeURIComponent(token)}`,
			{ method: "GET", idempotent: true },
			options,
		);
	}

	async removeBackupEmail(options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>("/2fa/backup-email", { method: "DELETE" }, options);
	}

	async backupEmailStatus(options: RequestOptions = {}): Promise<BackupEmailStatus> {
		return this.authenticated<BackupEmailStatus>(
			"/2fa/backup-email/status",
			{ method: "GET", idempotent: true },
			options,
		);
	}

	async addPhone(phoneNumber: string, options: RequestOptions = {}): Promise<void> {
		if (!phoneNumber) throw new Error("auth client: phone number is required");
		await this.authenticated<unknown>(
			"/phone",
			{ method: "POST", body: JSON.stringify({ phone_number: phoneNumber }) },
			options,
		);
	}

	async verifyPhone(code: string, options: RequestOptions = {}): Promise<void> {
		if (!code) throw new Error("auth client: phone verification code is required");
		await this.authenticated<unknown>(
			"/phone/verify",
			{ method: "POST", body: JSON.stringify({ code }) },
			options,
		);
	}

	async removePhone(options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>("/phone", { method: "DELETE" }, options);
	}

	async phoneStatus(options: RequestOptions = {}): Promise<PhoneStatus> {
		return this.authenticated<PhoneStatus>(
			"/phone/status",
			{ method: "GET", idempotent: true },
			options,
		);
	}

	async trustedDevices(options: RequestOptions = {}): Promise<TrustedDevice[]> {
		const data = await this.authenticated<{ devices?: TrustedDevice[] }>(
			"/2fa/trusted-devices",
			{ method: "GET", idempotent: true },
			options,
		);
		return data.devices ?? [];
	}

	async revokeTrustedDevice(id: string, options: RequestOptions = {}): Promise<void> {
		if (!id) throw new Error("auth client: trusted device ID is required");
		await this.authenticated<unknown>(
			`/2fa/trusted-devices/${encodeURIComponent(id)}`,
			{ method: "DELETE" },
			options,
		);
	}

	async revokeAllTrustedDevices(options: RequestOptions = {}): Promise<void> {
		await this.authenticated<unknown>("/2fa/trusted-devices", { method: "DELETE" }, options);
	}

	// ---------------------------------------------------------------------
	// Browser helpers: social start and WebAuthn
	// ---------------------------------------------------------------------

	/** Builds the browser URL for a social login start. The app_id query is required. */
	socialLoginUrl(provider: SupportedSocialProvider, redirectUri?: string): string {
		if (provider !== "google" && provider !== "facebook" && provider !== "github") {
			throw new Error(`auth client: unsupported social provider ${String(provider)}`);
		}
		const url = new URL(`${this.baseUrl}/auth/${provider}/login`);
		url.searchParams.set("app_id", this.appId);
		if (redirectUri) url.searchParams.set("redirect_uri", redirectUri);
		return url.toString();
	}

	/** Starts and completes a discoverable passkey login in the current browser. */
	async passkeyLogin(options: RequestOptions = {}, webAuthn?: WebAuthnLike): Promise<Tokens> {
		const { data } = await this.request<{ options: Record<string, unknown>; session_id: string }>(
			"/passkey/login/begin",
			{ method: "POST" },
			options,
		);
		const assertion = await (webAuthn ?? browserCredentials()).get(
			preparePasskeyRequestOptions(data.options),
		);
		if (!assertion) throw new Error("auth client: passkey assertion was cancelled");
		const { data: tokenData } = await this.request<TokenResponse>(
			"/passkey/login/finish",
			{
				method: "POST",
				body: JSON.stringify({
					session_id: data.session_id,
					credential: passkeyAssertionToJSON(assertion as PublicKeyCredential),
				}),
			},
			options,
		);
		const tokens = toTokens(tokenData);
		this.storage.save(tokens);
		return tokens;
	}

	/** Completes a passkey 2FA login challenge for the temporary login token. */
	async passkey2FALogin(
		tempToken: string,
		options: RequestOptions = {},
		webAuthn?: WebAuthnLike,
	): Promise<Tokens> {
		const { data } = await this.request<{ options: Record<string, unknown> }>(
			"/2fa/passkey/begin",
			{ method: "POST", body: JSON.stringify({ temp_token: tempToken }) },
			options,
		);
		const assertion = await (webAuthn ?? browserCredentials()).get(
			preparePasskeyRequestOptions(data.options),
		);
		if (!assertion) throw new Error("auth client: passkey assertion was cancelled");
		const { data: tokenData } = await this.request<TokenResponse>(
			"/2fa/passkey/finish",
			{
				method: "POST",
				body: JSON.stringify({
					temp_token: tempToken,
					credential: passkeyAssertionToJSON(assertion as PublicKeyCredential),
				}),
			},
			options,
		);
		const tokens = toTokens(tokenData);
		this.storage.save(tokens);
		return tokens;
	}

	/** Registers a new passkey for the authenticated user. */
	async passkeyRegister(
		name: string,
		options: RequestOptions = {},
		webAuthn?: WebAuthnLike,
	): Promise<void> {
		if (!name) throw new Error("auth client: passkey name is required");
		const data = await this.authenticated<{ options: Record<string, unknown> }>(
			"/passkey/register/begin",
			{ method: "POST" },
			options,
		);
		const credential = await (webAuthn ?? browserCredentials()).create(
			preparePasskeyRegistrationOptions(data.options),
		);
		if (!credential) throw new Error("auth client: passkey registration was cancelled");
		await this.authenticated<unknown>(
			"/passkey/register/finish",
			{
				method: "POST",
				body: JSON.stringify({
					name,
					credential: passkeyAttestationToJSON(credential as PublicKeyCredential),
				}),
			},
			options,
		);
	}

	// ---------------------------------------------------------------------
	// Passkey management (plain authenticated API; ceremonies above are browser-only)
	// ---------------------------------------------------------------------

	async passkeys(options: RequestOptions = {}): Promise<Passkey[]> {
		const data = await this.authenticated<{ passkeys?: Passkey[] }>(
			"/passkeys",
			{ method: "GET", idempotent: true },
			options,
		);
		return data.passkeys ?? [];
	}

	async renamePasskey(id: string, name: string, options: RequestOptions = {}): Promise<void> {
		if (!id) throw new Error("auth client: passkey ID is required");
		if (!name) throw new Error("auth client: passkey name is required");
		await this.authenticated<unknown>(
			`/passkeys/${encodeURIComponent(id)}`,
			{ method: "PUT", body: JSON.stringify({ name }) },
			options,
		);
	}

	async deletePasskey(id: string, options: RequestOptions = {}): Promise<void> {
		if (!id) throw new Error("auth client: passkey ID is required");
		await this.authenticated<unknown>(
			`/passkeys/${encodeURIComponent(id)}`,
			{ method: "DELETE" },
			options,
		);
	}

	// ---------------------------------------------------------------------
	// Activity logs
	// ---------------------------------------------------------------------

	async activityLogs(query: ActivityLogQuery = {}, options: RequestOptions = {}): Promise<ActivityLogPage> {
		const qs = queryString({
			page: query.page,
			limit: query.limit,
			event_type: query.eventType,
			start_date: query.startDate,
			end_date: query.endDate,
		});
		return this.authenticated<ActivityLogPage>(
			`/activity-logs${qs}`,
			{ method: "GET", idempotent: true },
			options,
		);
	}

	async activityLog(id: string, options: RequestOptions = {}): Promise<ActivityLog> {
		if (!id) throw new Error("auth client: activity-log ID is required");
		return this.authenticated<ActivityLog>(
			`/activity-logs/${encodeURIComponent(id)}`,
			{ method: "GET", idempotent: true },
			options,
		);
	}

	async activityLogEventTypes(options: RequestOptions = {}): Promise<string[]> {
		const data = await this.authenticated<{ event_types?: string[] }>(
			"/activity-logs/event-types",
			{ method: "GET", idempotent: true },
			options,
		);
		return data.event_types ?? [];
	}

	async exportActivityLogs(
		query: ActivityLogExportQuery = {},
		options: RequestOptions = {},
	): Promise<ActivityLogExportResult> {
		const format = query.format ?? "json";
		if (format !== "json" && format !== "csv") {
			throw new Error("auth client: activity-log export format must be json or csv");
		}
		const qs = queryString({
			format,
			event_type: query.eventType,
			start_date: query.startDate,
			end_date: query.endDate,
		});
		const response = await this.authenticatedResponse<ActivityLogExportJSON | string>(
			`/activity-logs/export${qs}`,
			{ method: "GET", idempotent: true },
			options,
		);
		const headerTruncated = response.headers.get("x-export-truncated") === "true";
		const contentType = response.headers.get("content-type") ?? "";
		if (format === "csv") {
			return {
				format,
				truncated: headerTruncated,
				contentType,
				csv: typeof response.data === "string" ? response.data : "",
			};
		}
		const json = response.data as ActivityLogExportJSON;
		return {
			format,
			truncated: headerTruncated || Boolean(json.truncated),
			contentType,
			json,
		};
	}

	// ---------------------------------------------------------------------
	// Organisation SSO
	// ---------------------------------------------------------------------

	/** Lists the enabled enterprise SSO providers and the app SSO policy. */
	async ssoProviders(options: RequestOptions = {}): Promise<SSOProviderList> {
		const { data } = await this.request<SSOProviderList>(
			`/auth/sso/${encodeURIComponent(this.appId)}/providers`,
			{ method: "GET", idempotent: true },
			options,
		);
		return data;
	}

	/**
	 * Builds the browser URL that starts an enterprise SSO login. It does not make a
	 * request: the browser must visit it so the API can set its state-binding cookie and
	 * redirect to the organisation IdP. redirectUri may be omitted.
	 */
	ssoStartUrl(providerId: string, redirectUri?: string): string {
		if (!providerId) throw new Error("auth client: SSO provider ID is required");
		const url = new URL(
			`${this.baseUrl}/auth/sso/${encodeURIComponent(this.appId)}/${encodeURIComponent(providerId)}/start`,
		);
		if (redirectUri) url.searchParams.set("redirect_uri", redirectUri);
		return url.toString();
	}

	/**
	 * Redeems the one-time sso_code returned to the frontend for tokens. The API binds the
	 * exchange to the browser that started the login, so this browser helper includes
	 * credentials (state cookie) in the request.
	 */
	async exchangeSSO(code: string, options: RequestOptions = {}): Promise<Tokens> {
		if (!code) throw new Error("auth client: SSO code is required");
		const { data } = await this.request<TokenResponse>(
			"/auth/sso/exchange",
			{ method: "POST", body: JSON.stringify({ code }), credentials: "include" },
			options,
		);
		const tokens = toTokens(data);
		if (!tokens.accessToken) {
			throw new Error("auth client: SSO exchange response carried no access token");
		}
		this.storage.save(tokens);
		return tokens;
	}

	// ---------------------------------------------------------------------
	// OIDC relying party
	// ---------------------------------------------------------------------

	async oidcDiscovery(options: RequestOptions = {}): Promise<OIDCConfiguration> {
		const { data } = await this.request<OIDCConfiguration>(
			`/oidc/${encodeURIComponent(this.appId)}/.well-known/openid-configuration`,
			{ method: "GET", skipAppId: true, idempotent: true },
			options,
		);
		return data;
	}

	/** Builds the URL to redirect the browser to (pure; no request is made). */
	authorizationUrl(config: OIDCConfiguration, request: AuthorizationRequest): string {
		const url = new URL(config.authorization_endpoint);
		url.searchParams.set("response_type", "code");
		url.searchParams.set("client_id", request.clientId);
		url.searchParams.set("redirect_uri", request.redirectUri);
		url.searchParams.set("scope", (request.scopes ?? ["openid", "profile", "email"]).join(" "));
		if (request.state) url.searchParams.set("state", request.state);
		if (request.nonce) url.searchParams.set("nonce", request.nonce);
		if (request.codeChallenge) {
			url.searchParams.set("code_challenge", request.codeChallenge);
			url.searchParams.set("code_challenge_method", "S256");
		}
		if (request.prompt) url.searchParams.set("prompt", request.prompt);
		if (request.loginHint) url.searchParams.set("login_hint", request.loginHint);
		return url.toString();
	}

	async exchangeCode(
		config: OIDCConfiguration,
		params: ExchangeCodeParams,
		options: RequestOptions = {},
	): Promise<OIDCTokens> {
		const form = new URLSearchParams({
			grant_type: "authorization_code",
			code: params.code,
			redirect_uri: params.redirectUri,
			client_id: params.clientId,
		});
		if (params.clientSecret) form.set("client_secret", params.clientSecret);
		if (params.codeVerifier) form.set("code_verifier", params.codeVerifier);

		const { data } = await this.request<OIDCTokens>(
			"",
			{
				method: "POST",
				body: form,
				absoluteUrl: config.token_endpoint,
				skipAppId: true,
			},
			options,
		);
		return data;
	}

	async userinfo(
		config: OIDCConfiguration,
		accessToken: string,
		options: RequestOptions = {},
	): Promise<Record<string, unknown>> {
		const { data } = await this.request<Record<string, unknown>>(
			"",
			{ method: "GET", absoluteUrl: config.userinfo_endpoint, token: accessToken, skipAppId: true, idempotent: true },
			options,
		);
		return data;
	}

	/** Fetches the provider key set, cached for five minutes per jwks_uri. */
	async jwks(config: OIDCConfiguration, options: RequestOptions = {}): Promise<JWK[]> {
		return this.fetchJwks(config, options, false);
	}

	private async fetchJwks(config: OIDCConfiguration, options: RequestOptions, force: boolean): Promise<JWK[]> {
		if (!force) {
			const cached = this.jwksCache.get(config.jwks_uri);
			if (cached && Date.now() - cached.fetchedAt < JWKS_TTL_MS) {
				return cached.keys;
			}
		}

		const { data } = await this.request<{ keys: JWK[] }>(
			"",
			{ method: "GET", absoluteUrl: config.jwks_uri, skipAppId: true, idempotent: true },
			options,
		);
		const keys = data.keys ?? [];
		this.jwksCache.set(config.jwks_uri, { keys, fetchedAt: Date.now() });
		return keys;
	}

	/**
	 * Verifies an RS256 ID token against the provider's JWKS and returns its claims.
	 *
	 * The checks follow OpenID Connect Core §3.1.3.7: signature, issuer, audience
	 * (options.clientId), nonce when expected, exp and iat/nbf with leeway. An unknown
	 * kid refetches the JWKS once, which is what a signing-key rotation looks like to a
	 * relying party. Failures throw IdTokenError with a `code`.
	 */
	async verifyIdToken(
		config: OIDCConfiguration,
		rawToken: string,
		options: VerifyIdTokenOptions,
		requestOptions: RequestOptions = {},
	): Promise<IDTokenClaims> {
		const parsed = parseIdToken(rawToken);
		if (parsed.header.alg !== "RS256") {
			throw new IdTokenError("malformed", `unsupported algorithm ${parsed.header.alg ?? "(missing)"}`);
		}

		const kid = parsed.header.kid;
		const keys = await this.jwks(config, requestOptions);
		let jwk = findRsaKey(keys, kid);
		if (!jwk) {
			const refreshed = await this.fetchJwks(config, requestOptions, true);
			jwk = findRsaKey(refreshed, kid);
		}
		if (!jwk) {
			throw new IdTokenError("key_not_found", `no signing key for kid ${kid ?? "(missing)"}`);
		}

		const valid = await verifyIdTokenSignature(parsed, jwk);
		if (!valid) {
			throw new IdTokenError("signature", "ID token signature is invalid");
		}

		return validateIdTokenClaims(parsed.payload, config, options);
	}

	// ---------------------------------------------------------------------
	// Plumbing
	// ---------------------------------------------------------------------

	private async performRefresh(options: RequestOptions): Promise<Tokens> {
		const current = this.storage.load();
		if (!current?.refreshToken) {
			throw new Error("auth client: no refresh token stored");
		}

		try {
			const { data } = await this.request<TokenResponse>(
				"/refresh-token",
				{ method: "POST", body: JSON.stringify({ refresh_token: current.refreshToken }) },
				options,
			);
			const tokens = toTokens(data, current.refreshToken);
			this.storage.save(tokens);
			return tokens;
		} catch (error) {
			this.storage.clear();
			throw error;
		}
	}

	private async authenticated<T>(path: string, init: InternalInit, options: RequestOptions): Promise<T> {
		const { data } = await this.authenticatedResponse<T>(path, init, options);
		return data;
	}

	private async authenticatedResponse<T>(
		path: string,
		init: InternalInit,
		options: RequestOptions,
	): Promise<{ data: T; headers: Headers }> {
		const current = this.storage.load();
		try {
			return await this.request<T>(path, { ...init, token: current?.accessToken }, options);
		} catch (error) {
			const canRefresh = ApiError.isStatus(error, 401) && Boolean(current?.refreshToken) && path !== "/refresh-token";
			if (!canRefresh) {
				throw error;
			}

			await this.refresh(options);
			const fresh = this.storage.load();
			return this.request<T>(path, { ...init, token: fresh?.accessToken }, options);
		}
	}

	private async request<T>(
		path: string,
		init: InternalInit,
		options: RequestOptions,
	): Promise<{ status: number; data: T; headers: Headers }> {
		const url = init.absoluteUrl ?? `${this.baseUrl}${path}`;
		const isForm = init.body instanceof URLSearchParams;

		const headers = new Headers(init.headers);
		if (!init.skipAppId) headers.set("X-App-ID", this.appId);
		if (init.token) headers.set("Authorization", `Bearer ${init.token}`);
		headers.set("Accept", "application/json");
		headers.set("User-Agent", this.userAgent);
		if (init.body !== undefined && !isForm) headers.set("Content-Type", "application/json");
		if (isForm) headers.set("Content-Type", "application/x-www-form-urlencoded");

		const signal = combineSignals(options.signal, this.timeoutMs);

		for (let attempt = 0; ; attempt++) {
			let response: Response;
			try {
				response = await this.fetchImpl(url, { ...init, headers, signal });
			} catch (error) {
				if (isAbort(error, options.signal)) {
					throw error;
				}
				throw error;
			}

			const text = await response.text();
			const data = parseBody(text, response.headers.get("content-type"));

			if (response.ok) {
				return { status: response.status, data: data as T, headers: response.headers };
			}

			if (init.idempotent && attempt < this.retries && retryableStatus(response.status)) {
				await sleep(backoffMs(attempt, response.headers.get("retry-after")), signal);
				continue;
			}

			throw new ApiError(response.status, messageOf(data, response.statusText), {
				requestId: response.headers.get("x-request-id") ?? undefined,
				body: data,
			});
		}
	}
}

function queryString(values: Record<string, string | number | undefined>): string {
	const params = new URLSearchParams();
	for (const [key, value] of Object.entries(values)) {
		if (value !== undefined && value !== "") params.set(key, String(value));
	}
	const encoded = params.toString();
	return encoded ? `?${encoded}` : "";
}

function toTokens(data: TokenResponse, fallbackRefresh = ""): Tokens {	const refreshToken = data.refresh_token || fallbackRefresh;
	return {
		accessToken: data.access_token,
		refreshToken,
		expiresAt: jwtExpiry(data.access_token),
	};
}

/** Reads exp from a JWT without verifying it; the API stays the authority. */
function jwtExpiry(token: string | undefined): number | undefined {
	if (!token) return undefined;
	const parts = token.split(".");
	if (parts.length !== 3) return undefined;
	try {
		const payload = JSON.parse(base64UrlDecode(parts[1] ?? "")) as { exp?: number };
		return typeof payload.exp === "number" ? payload.exp : undefined;
	} catch {
		return undefined;
	}
}

function base64UrlDecode(value: string): string {
	const padded = value.replace(/-/g, "+").replace(/_/g, "/");
	const binary = atob(padded.padEnd(padded.length + ((4 - (padded.length % 4)) % 4), "="));
	const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0));
	return new TextDecoder().decode(bytes);
}

function parseBody(text: string, contentType: string | null): unknown {
	if (!text) return undefined;
	if (contentType && contentType.includes("json")) {
		try {
			return JSON.parse(text);
		} catch {
			return text;
		}
	}
	return text;
}

function messageOf(data: unknown, fallback: string): string {
	if (data && typeof data === "object") {
		const record = data as Record<string, unknown>;
		if (typeof record.error === "string") return record.error;
		if (typeof record.message === "string") return record.message;
	}
	return fallback || "request failed";
}

function retryableStatus(status: number): boolean {
	return status === 429 || (status >= 500 && status <= 599);
}

function backoffMs(attempt: number, retryAfter: string | null): number {
	if (retryAfter) {
		const seconds = Number(retryAfter);
		if (Number.isFinite(seconds) && seconds >= 0) {
			return Math.min(seconds * 1000, 5000);
		}
	}
	return Math.min(200 * 2 ** attempt, 5000);
}

function combineSignals(signal: AbortSignal | undefined, timeoutMs: number): AbortSignal | undefined {
	const timeout = timeoutMs > 0 && typeof AbortSignal.timeout === "function" ? AbortSignal.timeout(timeoutMs) : undefined;
	if (!signal) return timeout;
	if (!timeout) return signal;
	if (typeof AbortSignal.any === "function") return AbortSignal.any([signal, timeout]);
	return signal;
}

function isAbort(error: unknown, signal: AbortSignal | undefined): boolean {
	if (signal?.aborted) return true;
	return error instanceof DOMException && error.name === "AbortError";
}

function sleep(ms: number, signal: AbortSignal | undefined): Promise<void> {
	return new Promise((resolve, reject) => {
		if (signal?.aborted) {
			reject(signal.reason ?? new DOMException("Aborted", "AbortError"));
			return;
		}
		const timer = setTimeout(() => {
			signal?.removeEventListener("abort", onAbort);
			resolve();
		}, ms);
		const onAbort = () => {
			clearTimeout(timer);
			reject(signal?.reason ?? new DOMException("Aborted", "AbortError"));
		};
		signal?.addEventListener("abort", onAbort, { once: true });
	});
}

