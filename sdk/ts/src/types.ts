/** Public types shared by the client. */

export interface Tokens {
	accessToken: string;
	refreshToken: string;
	/** Unix seconds, parsed from the access token's exp claim when it is a JWT. */
	expiresAt?: number;
}

export interface User {
	id: string;
	email: string;
	email_verified: boolean;
	name?: string;
	first_name?: string;
	last_name?: string;
	profile_picture?: string;
	locale?: string;
	two_fa_enabled: boolean;
	two_fa_method?: string;
	has_password: boolean;
	roles?: string[];
	created_at?: string;
	updated_at?: string;
	social_accounts?: SocialAccount[];
}

export interface ProfileUpdate {
	name?: string;
	first_name?: string;
	last_name?: string;
	profile_picture?: string;
	locale?: string;
}

export interface SocialAccount {
	id: string;
	provider: string;
	provider_user_id: string;
	email?: string;
	name?: string;
	first_name?: string;
	last_name?: string;
	profile_picture?: string;
	username?: string;
	locale?: string;
	created_at: string;
	updated_at: string;
}

export interface Session {
	id: string;
	ip_address: string;
	user_agent: string;
	created_at: string;
	last_active: string;
	is_current: boolean;
}

export interface BackupEmailStatus {
	backup_email?: string;
	verified: boolean;
	pending_email?: string;
}

export interface PhoneStatus {
	phone_number?: string;
	verified: boolean;
}

export interface Passkey {
	id: string;
	name: string;
	created_at: string;
	last_used_at?: string;
	backup_eligible: boolean;
	backup_state: boolean;
	transports: string[];
}

export interface TrustedDevice {
	id: string;
	name: string;
	user_agent?: string;
	ip_address?: string;
	last_used_at: string;
	expires_at: string;
	created_at: string;
}

export interface ActivityLog {
	id: string;
	user_id: string;
	organization_id?: string;
	event_type: string;
	timestamp: string;
	ip_address: string;
	user_agent: string;
	details?: unknown;
	is_anomaly: boolean;
	severity: string;
}

export interface Pagination {
	page: number;
	limit: number;
	total_records: number;
	total_pages: number;
	has_next: boolean;
	has_previous: boolean;
}

export interface ActivityLogPage {
	data: ActivityLog[];
	pagination: Pagination;
}

export interface ActivityLogQuery {
	page?: number;
	limit?: number;
	eventType?: string;
	startDate?: string;
	endDate?: string;
}

export interface ActivityLogExportQuery {
	format?: "json" | "csv";
	eventType?: string;
	startDate?: string;
	endDate?: string;
}

export interface ActivityLogExportJSON {
	data: ActivityLog[];
	count: number;
	truncated: boolean;
	exported_at: string;
}

export interface ActivityLogExportResult {
	format: "json" | "csv";
	truncated: boolean;
	contentType: string;
	json?: ActivityLogExportJSON;
	csv?: string;
}

export interface TwoFAChallenge {
	tempToken: string;
	method: string;
	smsRecoveryAvailable: boolean;
}

export type LoginResult =
	| { tokens: Tokens; challenge?: undefined }
	| { tokens?: undefined; challenge: TwoFAChallenge };

export interface TOTPSetup {
	secret: string;
	qrCodeUrl: string;
}

export interface OIDCConfiguration {
	issuer: string;
	authorization_endpoint: string;
	token_endpoint: string;
	userinfo_endpoint: string;
	jwks_uri: string;
	end_session_endpoint?: string;
	scopes_supported?: string[];
	response_types_supported?: string[];
	code_challenge_methods_supported?: string[];
}

export interface OIDCTokens {
	access_token: string;
	refresh_token?: string;
	id_token?: string;
	token_type: string;
	expires_in: number;
	scope?: string;
}

export interface JWK {
	kty: string;
	kid?: string;
	alg?: string;
	use?: string;
	n?: string;
	e?: string;
}

export interface AuthorizationRequest {
	clientId: string;
	redirectUri: string;
	scopes?: string[];
	state?: string;
	nonce?: string;
	codeChallenge?: string;
	prompt?: string;
	loginHint?: string;
}

export interface ExchangeCodeParams {
	code: string;
	redirectUri: string;
	clientId: string;
	clientSecret?: string;
	codeVerifier?: string;
}

export interface SSOProvider {
	id: string;
	name: string;
	kind: string;
}

export interface SSOProviderList {
	providers: SSOProvider[];
	sso_required: boolean;
}

/** Per-call options: abort support and extra headers. */
export interface RequestOptions {
	signal?: AbortSignal;
	headers?: Record<string, string>;
}

export type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;
