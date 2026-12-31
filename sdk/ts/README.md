# Auth API TypeScript client

Dependency-free TypeScript/JavaScript client for the public Auth API: authentication
(including magic-link request/verify and passkey list/rename/delete), OIDC helpers,
enterprise SSO, profile/social/session self-service, 2FA/phone/trusted devices, activity
logs, webhook signature verification and generated API schema types. The 0.2.0 client
targets server API v2.4.0.

```bash
npm install @gjovanovicst/auth-api-client@0.2.0
```

```ts
import { AuthClient } from "@gjovanovicst/auth-api-client";

const client = new AuthClient({
  baseUrl: "https://auth.example.com",
  appId: "00000000-0000-0000-0000-000000000001",
});
await client.login("user@example.com", "Str0ng!Passw0rd");
const user = await client.profile();
```

The package ships ESM, CommonJS, declarations and source maps, uses platform `fetch` and
Web Crypto, and runs in browsers, Node 20+, Deno and edge runtimes. Browser-only helpers
cover social login start URLs and WebAuthn/passkey login, registration and 2FA ceremonies;
credentials/private keys never leave the browser through the SDK. Admin API keys and SCIM
tokens are intentionally not handled by this browser-oriented SDK.

See the full guide: [TypeScript SDK](https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/user/integrate/16-typescript-sdk.md).
