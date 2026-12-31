export { AuthClient, type AuthClientOptions } from "./client.js";
export { ApiError } from "./errors.js";
export {
	IdTokenError,
	type IDTokenClaims,
	type IdTokenErrorCode,
	type VerifyIdTokenOptions,
} from "./idtoken.js";
export { generatePkce, randomState, type PkceChallenge } from "./pkce.js";
export type { SupportedSocialProvider, WebAuthnLike } from "./passkey.js";
export {
	WEBHOOK_SIGNATURE_HEADER,
	WEBHOOK_SIGNATURE_PREFIX,
	signWebhookPayload,
	verifyWebhookSignature,
	type WebhookPayload,
} from "./webhook.js";
export { MemoryTokenStorage, WebStorageTokenStorage, type TokenStorage } from "./storage.js";
export type {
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
	SSOProvider,
	SSOProviderList,
	TOTPSetup,
	Tokens,
	TrustedDevice,
	TwoFAChallenge,
	User,
} from "./types.js";
