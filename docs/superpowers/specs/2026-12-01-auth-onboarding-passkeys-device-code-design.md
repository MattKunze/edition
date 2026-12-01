# Edition Authentication Design Specification: First-Run Onboarding, Passkeys & Device Code Flow

**Date:** 2026-12-01
**Status:** Draft for approval
**Target implementers & testers:** `lunaroute/deepseek-4.1-flash` subagents (2 review rounds) + backstop verification
**Related issue:** [obra/edition#5](https://github.com/obra/edition/issues/5) (Agent-forward CLI, primary consumer of Device Code auth)

---

## 1. Overview & Goals

Protect Edition on a Tailscale tailnet with modern, ergonomic authentication while keeping setup zero-friction and laying clean groundwork for future multi-account support:

1. **First-run password onboarding:** When Edition starts with no configured user and `EDITION_AUTH_DISABLED` is not set, opening the web app presents a one-time First-Run Setup screen (username + password + confirm). Submitting atomically creates the owner account in SQLite, signs the browser in, and permanently locks onboarding.
2. **Passkey (WebAuthn) login & post-login enrollment offer:**
   - Users can sign in with a passkey (Face ID, Touch ID, iCloud Keychain, 1Password, security key) or password.
   - After **any** login that was not by passkey (first-run setup or password sign-in), when the browser is in a Secure Context (`https://` or `http://localhost`) with `PublicKeyCredential`, Edition immediately offers a non-blocking **"Set up a passkey"** prompt (`Add passkey` / `Not now`).
   - Passkeys can be added, labeled per device (e.g. MacBook, iPhone Duo, iPad), and revoked anytime from Settings -> Account.
3. **RFC 8628 Device Code authentication for API clients:**
   - Headless CLI tools, scripts, and remote clients request a short-lived device code (`POST /api/auth/device/start`), display a short verification URL + 8-character user code (`https://magic-kingdom.trout-rigel.ts.net/device?code=K7PM-4W9X`), and poll `POST /api/auth/device/token`.
   - The user opens `/device` in any browser (logging in via Passkey or password if needed, preserving the URL), sees the client name, and clicks **Approve** or **Deny**.
   - On approval, the polling client receives a standard `ed_...` Bearer token once (backed by the existing `api_tokens` table, manageable and revocable in Settings -> Capture -> API tokens). Plaintext API tokens are never stored in the database.
4. **Tailscale HTTPS serving:**
   - Front Edition with `tailscale serve --bg --https=443 http://127.0.0.1:8080` and configure `EDITION_PUBLIC_URL=https://magic-kingdom.trout-rigel.ts.net`, providing the Secure Context required by WebAuthn/Passkeys on Safari, iOS Safari (iPhone Duo), and Chrome.

### Explicit non-goals (out of scope for v1)
- Multi-account data partitioning (`user_feeds`, per-user read state, per-user streams) — tracked separately; v1 introduces the `users` table and `user_id` foreign keys on auth tables (`passkeys`, `api_tokens`, `device_auth_codes`) so multi-account support later builds on top without reworking auth.
- OAuth2 social login / OIDC / email password-reset flows (personal self-hosted tailnet deployment; local recovery uses `edition reset-password`).
- Zero Push or Notification APIs (standing project constraint).

---

## 2. Auth Precedence, Compatibility & Configuration

### Environment variables (`internal/config/config.go` & `compose.yaml`)
Add to `config.Config`, `config_test.go` (`allEnvVars`), and `compose.yaml`:
- `EDITION_AUTH_DISABLED` (`bool`, default `false`): explicit opt-out for local dev/testing. When `true`, all requests are allowed and `GET /api/auth/status` returns `{ auth_enabled: false, setup_required: false, authenticated: true }`.
- `EDITION_PUBLIC_URL` (`string`, default `""`): canonical external origin such as `https://magic-kingdom.trout-rigel.ts.net`. Drives WebAuthn default RP ID (hostname), WebAuthn default RP Origin, and Device Code `verification_uri` / `verification_uri_complete`. Trailing slashes are trimmed.
- `EDITION_RP_ID` (`string`, default `""`): optional WebAuthn Relying Party ID override (defaults to `EDITION_PUBLIC_URL`'s hostname; falls back to `localhost` when neither is set and request is local).
- `EDITION_RP_ORIGINS` (`string`, default `""`): optional comma-separated allowed WebAuthn origins (defaults to `EDITION_PUBLIC_URL` when set).
- `EDITION_API_TOKEN` (already in `config.Config`, add forwarding in `compose.yaml`).

### Mode resolution precedence (exact, deterministic)
1. **Explicitly disabled (`EDITION_AUTH_DISABLED=true`, or bare `api.NewAuthManager("", "", "")` / `Auth: nil` with no `AuthService` wired in unit tests):**
   - `auth_enabled: false`, `setup_required: false`, `authenticated: true`.
2. **DB user exists (`SELECT count(*) FROM users > 0`):**
   - `auth_enabled: true`, `setup_required: false`.
   - Password login verifies against `users.password_hash` (bcrypt). Passkey login verifies against `passkeys`. Bearer tokens verify against `api_tokens` (and `EDITION_API_TOKEN` if set).
3. **Env password configured (`EDITION_PASSWORD` or `EDITION_PASSWORD_HASH` non-empty, `users` table empty):**
   - `auth_enabled: true`, `setup_required: false`.
   - Preserves existing env-only single-user deployments and existing tests (`internal/app/app_saved_test.go`, `internal/api/auth_test.go`, `internal/api/handlers_test.go`). Passkey registration requires a DB user (`passkeys_enabled: false` in env-only mode).
4. **First-run onboarding (`!EDITION_AUTH_DISABLED`, `users` table empty, no env password, `AuthService` wired):**
   - `auth_enabled: true`, `setup_required: true`, `authenticated: false`.
   - Every protected `/api/*` endpoint returns `401 Unauthorized` until `POST /api/auth/setup` creates the owner user.

### Existing constructor & test compatibility (mandatory)
- Keep the 3-argument `api.NewAuthManager(password, passwordHash, sessionSecret string)` signature intact; wire DB auth/passkeys/rate-limiter via fluent `With...` builder methods (`WithAuthService`, `WithAuthDisabled`, `WithRateLimiter`).
- Keep `TokenService.CreateToken(ctx, name)` and `api.TokenVerifier.VerifyToken(ctx, plaintext) (bool, error)` signatures intact; add `TokenService.CreateTokenTx(ctx, tx, name, userID)` alongside them.
- `RequireSession` passes through when `!auth.Enabled()` (preserving `internal/api/handlers_saved_test.go:382-427` `TestTokenAPIEndpoints`).
- Update `cmd/edition/main_test.go:379-395` (`testConfig()`) to set `AuthDisabled: true` so the existing unauthenticated CLI/pipeline E2E test continues to run cleanly.
- Make all newly added fields on `AuthStatus` in `web/src/api/types.ts` optional (`setup_required?`, `auth_method?`, `username?`, `passkey_count?`, `passkeys_enabled?`) so existing frontend test fixtures keep compiling without churn.
- Keep `login(password: string, username?: string)` posting `{ password }` when `username` is absent (preserving `web/src/api/client.test.ts:134,148` and `web/src/state/readerStore.test.ts:826,835`).

### Persistent session signing secret
- When `EDITION_SESSION_SECRET` is set in env, use it directly.
- When `EDITION_SESSION_SECRET` is empty and a DB is wired (`app.New`), load or atomically generate-and-store a random 32-byte hex secret under `app_settings (key = 'session_secret')`. Container restarts therefore never log users out.

### New Go dependency
- `github.com/go-webauthn/webauthn v0.18.2` (verified pure Go, zero `import "C"` in module or runtime deps, `go 1.26.0` & `CGO_ENABLED=0` compatible with `golang:1.26-alpine`).

---

## 3. Data Model & Migration (`internal/db/migrations/007_auth_passkeys_device_codes.sql`)

Create `internal/db/migrations/007_auth_passkeys_device_codes.sql`:

```sql
-- Persistent app settings (session signing secret), owner user accounts,
-- WebAuthn passkeys, ephemeral WebAuthn challenges, and RFC 8628 device codes.

CREATE TABLE app_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE TABLE users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT UNIQUE NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'owner'
        CONSTRAINT users_role_check CHECK (role IN ('owner', 'member')),
    session_version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE TABLE passkeys (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    credential_id BLOB UNIQUE NOT NULL,
    public_key BLOB NOT NULL,
    attestation_type TEXT NOT NULL DEFAULT '',
    aaguid BLOB,
    sign_count INTEGER NOT NULL DEFAULT 0,
    transports_json TEXT NOT NULL DEFAULT '[]',
    backup_eligible INTEGER NOT NULL DEFAULT 0
        CONSTRAINT passkeys_backup_eligible_check CHECK (backup_eligible IN (0, 1)),
    backup_state INTEGER NOT NULL DEFAULT 0
        CONSTRAINT passkeys_backup_state_check CHECK (backup_state IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    last_used_at TEXT
);

CREATE INDEX idx_passkeys_user ON passkeys (user_id, created_at DESC, id DESC);

CREATE TABLE webauthn_challenges (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CONSTRAINT webauthn_challenges_kind_check CHECK (kind IN ('register', 'login')),
    user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,
    session_json TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE INDEX idx_webauthn_challenges_expires ON webauthn_challenges (expires_at);

CREATE TABLE device_auth_codes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_code_hash TEXT UNIQUE NOT NULL,
    user_code TEXT UNIQUE NOT NULL,
    client_name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending'
        CONSTRAINT device_auth_codes_status_check CHECK (status IN ('pending', 'approved', 'denied', 'consumed')),
    approved_by_user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,
    poll_interval_sec INTEGER NOT NULL DEFAULT 5,
    last_polled_at TEXT,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE INDEX idx_device_auth_codes_expires ON device_auth_codes (expires_at);

ALTER TABLE api_tokens ADD COLUMN user_id INTEGER REFERENCES users(id) ON DELETE CASCADE;
```

### Schema & `pg2sqlite` test updates
- `internal/db/migrate_test.go`:
  - Add `"007_auth_passkeys_device_codes.sql"` to `wantVersions` (`:221-224`).
  - Add `"app_settings"`, `"users"`, `"passkeys"`, `"webauthn_challenges"`, `"device_auth_codes"` to `tables` (`:234-242`).
  - Add `"idx_passkeys_user"`, `"idx_webauthn_challenges_expires"`, `"idx_device_auth_codes_expires"` to `indexes` (`:255-271`).
  - Update `TestSchemaColumnInventory` (`:579`, `:612-614`): add `"user_id"` to `api_tokens` (7 columns total) and add column inventories for all 5 new tables.
- `cmd/pg2sqlite/main_test.go`: add the 5 new SQLite-only tables (`app_settings`, `users`, `passkeys`, `webauthn_challenges`, `device_auth_codes`) to `derivedSQLiteTables` (`:266-272`).

---

## 4. Session Cookies, Auth Middlewares & Security Controls

### Signed session cookie (`internal/api/auth.go`)
- Cookie name stays `edition_session`, `HttpOnly: true`, `SameSite: Lax`, `Path: "/"`, `MaxAge: 30 days`, `Secure: secureCookie(r)` (true on `r.TLS != nil` or `X-Forwarded-Proto: https`, which `tailscale serve` sets automatically).
- Payload format: `base64url(json) + "." + hex(hmac-sha256(secret, base64url(json)))`:
  ```go
  type SessionClaims struct {
      UserID         int64  `json:"uid"`          // 0 in legacy env-only mode
      Username       string `json:"u,omitempty"`
      AuthMethod     string `json:"m"`            // "password" | "passkey"
      SessionVersion int    `json:"v"`            // must match users.session_version when uid > 0
      ExpiresAt      int64  `json:"exp"`
  }
  ```
- Validation checks signature (constant-time `hmac.Equal`), expiry (`now.Unix() < exp`), and when `uid > 0` verifies `users.session_version == claims.SessionVersion` via `AuthService` (so password changes and "Sign out everywhere" immediately invalidate all prior cookies).

### Two explicit route middlewares
1. **`auth.RequireAuth` (session cookie OR Bearer token):**
   - Protects all normal reader & API endpoints (`/api/sidebar`, `/api/sync`, `/api/stream`, `/api/articles/*`, `/api/clusters/*`, `/api/saved*`, `/api/feeds*`, `/api/topics*`, `/api/editions*`, `/api/settings/prompts*`).
   - Unchanged rule: if an `Authorization: Bearer ...` header is present and invalid, reject with `401` immediately without falling back to the session cookie.
2. **`auth.RequireSession` (browser session cookie ONLY when auth is enabled):**
   - Passes through when `!auth.Enabled()`.
   - When auth is enabled: rejects Bearer API tokens with `403 Forbidden` (`{"error":"browser session required"}`) and unauthenticated requests with `401 Unauthorized`.
   - Protects high-privilege account & credential endpoints so a compromised CLI/Shortcut Bearer token can **never** mint more tokens, register a rogue passkey, approve another device code, or change the password:
     - `POST /api/auth/password`
     - `POST /api/auth/logout-all`
     - `POST /api/auth/passkey/register/begin`, `POST /api/auth/passkey/register/finish`
     - `GET /api/settings/passkeys`, `DELETE /api/settings/passkeys/{id}`
     - `GET /api/auth/device/lookup`, `POST /api/auth/device/approve`
     - `GET /api/settings/tokens`, `POST /api/settings/tokens`, `DELETE /api/settings/tokens/{id}`

### Per-IP rate limiting & Docker-bridge proxy trust (`internal/api/ratelimit.go`)
Simple in-memory sliding-window limiter (bounded map with periodic eviction, zero external deps):
- `POST /api/auth/login` and `POST /api/auth/passkey/login/finish`: max 10 attempts per client IP per 5 minutes -> `429 Too Many Requests` with `Retry-After`.
- `POST /api/auth/device/start`: max 10 starts per client IP per 5 minutes -> `429 Too Many Requests`.
- `GET /api/auth/device/lookup` and `POST /api/auth/device/approve`: max 15 requests per client IP per 5 minutes -> `429 Too Many Requests`.
- **Client IP extraction behind Docker + `tailscale serve`:** Because `compose.yaml` publishes `0.0.0.0:8080:8080` on a Docker bridge network, traffic proxied by host `tailscale serve` arrives inside the container with a private Docker bridge gateway `RemoteAddr` (e.g. `172.17.0.1` / `172.18.0.1`), NOT `127.0.0.1`. Therefore trust the left-most IP in `X-Forwarded-For` whenever `r.RemoteAddr`'s IP is loopback (`ip.IsLoopback()`) OR private (`ip.IsPrivate()`, covering Docker bridge gateways on a tailnet/local host); otherwise use `r.RemoteAddr`'s IP directly.

---

## 5. Backend Services & HTTP API Contracts

### 5.1 Auth & Onboarding (`internal/service/auth.go`, `internal/api/handlers_auth.go`)

#### `GET /api/auth/status` (public, `Cache-Control: no-store`)
Response `200 OK`:
```json
{
  "auth_enabled": true,
  "setup_required": false,
  "authenticated": true,
  "auth_method": "password",
  "username": "jesse",
  "passkey_count": 1,
  "passkeys_enabled": true
}
```
- `auth_method`: `"password"`, `"passkey"`, or omitted/empty when unauthenticated or auth disabled.
- `passkeys_enabled`: `true` when DB-user auth is active (or onboarding will create a DB user) and the configured/effective WebAuthn origin is HTTPS or `localhost`.

#### `POST /api/auth/setup` (public, first-run only)
Request: `{ "username": "jesse", "password": "..." }`
- Validation:
  - `username`: trimmed, 1-40 chars matching `^[a-zA-Z0-9._-]+$`, stored lowercase.
  - `password`: 8-72 bytes (bcrypt hard limit is 72 bytes; reject >72 with clear `400` `"password must be between 8 and 72 bytes"`).
- Compute `bcrypt.GenerateFromPassword(..., bcrypt.DefaultCost)` BEFORE opening the SQLite write transaction so the write lock is held < 1ms.
- Inside a single write transaction (`db.Begin`): check `SELECT count(*) FROM users`: if `> 0` (or if env password is set or `AuthDisabled`), roll back and return `409 Conflict` (`{"error":"setup already completed"}`). Insert owner user (`role = 'owner'`, `session_version = 1`).
- Set `edition_session` cookie (`auth_method: "password"`), return `201 Created` with full `AuthStatus` payload.

#### `POST /api/auth/login` (public, rate-limited)
Request: `{ "username"?: "jesse", "password": "..." }`
- When DB users exist: if 1 user exists and `username` is omitted, match that single user; if `username` is provided (or >1 users exist), match `lower(username)`. Run a dummy bcrypt check on unknown username to avoid timing oracles.
- When env-only mode: verify against `EDITION_PASSWORD_HASH` / `EDITION_PASSWORD` as today.
- Sets `edition_session` cookie (`auth_method: "password"`), returns `200 OK` with full `AuthStatus`. Invalid credentials -> `401 Unauthorized` (`{"error":"invalid credentials"}`).

#### `POST /api/auth/logout` (public)
- Clears `edition_session` cookie, returns `200 OK` with `AuthStatus` (`authenticated: false`).

#### `POST /api/auth/logout-all` (`RequireSession`)
- Increments `users.session_version = session_version + 1` for the current DB user, clears current cookie, returns `200 OK` (`authenticated: false`).

#### `POST /api/auth/password` (`RequireSession`)
Request: `{ "current_password": "...", "new_password": "..." }`
- Requires DB-user mode (`400` in env-only mode).
- Verifies `current_password`, validates `new_password` (8-72 bytes), hashes with bcrypt outside write tx, updates `password_hash`, increments `session_version` (invalidating all other sessions), re-issues a fresh cookie for the current browser keeping current `auth_method`, returns `200 OK` `{ "status": "ok" }`.

### 5.2 Passkeys / WebAuthn (`internal/service/passkeys.go`, `internal/api/handlers_passkeys.go`)

Uses `github.com/go-webauthn/webauthn/webauthn`:
- `WebAuthnID()` = 8-byte big-endian `user.ID`.
- `ResidentKey`: `protocol.ResidentKeyRequirementPreferred`, `UserVerification`: `protocol.VerificationPreferred`.
- **Single-use challenge storage (`webauthn_challenges`):** 5-minute TTL, prune expired rows on begin/finish, consume atomically via `DELETE FROM webauthn_challenges WHERE id = ? AND kind = ? AND expires_at > ? RETURNING user_id, session_json`.
- **WebAuthn Origin & RP ID resolution:** built from `EDITION_PUBLIC_URL` / `EDITION_RP_ID` / `EDITION_RP_ORIGINS` (for local dev with neither configured, allows `http://localhost:*` / `http://127.0.0.1:*`; rejects non-HTTPS non-localhost origins with `400` `"passkeys require HTTPS"`).

#### Endpoints
1. `POST /api/auth/passkey/register/begin` (`RequireSession`) -> `200 OK` `{ "challenge_id": "...", "options": <CredentialCreation> }` (excludes existing credential IDs).
2. `POST /api/auth/passkey/register/finish` (`RequireSession`):
   - Body `{ "challenge_id": "...", "name"?: "iPhone Duo", "credential": <PublicKeyCredential JSON> }`.
   - Consumes challenge atomically, validates attestation, inserts `passkeys` row (name trimmed, default `"Passkey"`, max 80 runes).
   - Upgrades current browser's `edition_session` cookie to `auth_method: "passkey"` and returns `201 Created` `{ "passkey": PasskeyRecord, "auth": AuthStatus }`.
3. `POST /api/auth/passkey/login/begin` (public) -> `200 OK` `{ "challenge_id": "...", "options": <CredentialAssertion> }` (discoverable login by default; optional `username` narrows `allowCredentials`).
4. `POST /api/auth/passkey/login/finish` (public, rate-limited):
   - Body `{ "challenge_id": "...", "credential": <PublicKeyCredential JSON> }`.
   - Consumes challenge atomically, verifies assertion, rejects `credential.Flags.CloneWarning`, updates `passkeys.sign_count` and `last_used_at = db.Now()`, sets `edition_session` cookie with `auth_method: "passkey"`, returns `200 OK` with full `AuthStatus`.
5. `GET /api/settings/passkeys` (`RequireSession`, `Cache-Control: no-store`) -> `200 OK` `{ "passkeys": PasskeyRecord[] }` (`id`, `name`, `created_at`, `last_used_at`, `backup_eligible`, `backup_state` — never raw public key bytes).
6. `DELETE /api/settings/passkeys/{id}` (`RequireSession`) -> `204 No Content` (`404` if not found).

### 5.3 RFC 8628 Device Code Flow (`internal/service/device_auth.go`, `internal/api/handlers_device_auth.go`)

1. **`POST /api/auth/device/start` (public, rate-limited):**
   - Body: `{ "client_name": "edition-cli (macbook)" }` (trimmed, 1-80 runes -> `400` if invalid).
   - Prunes expired rows; generates 32-byte base64url `device_code` (only SHA-256 hex stored in `device_code_hash`) and 8-char unambiguous `user_code` (`ABCDEFGHJKLMNPQRSTUVWXYZ23456789`, stored uppercase without dash, returned formatted `XXXX-XXXX`), `expires_in: 600`, `interval: 5`.
   - Builds `verification_uri` (`<base>/device`) and `verification_uri_complete` (`<base>/device?code=XXXX-XXXX`) from `EDITION_PUBLIC_URL` (fallback request scheme + host).
   - Returns `200 OK` `{ device_code, user_code, verification_uri, verification_uri_complete, expires_in, interval }`.
2. **`POST /api/auth/device/token` (public):**
   - Body: `{ "device_code": "..." }`.
   - Inside a write transaction:
     - Missing or `consumed` -> `400 {"error":"invalid_grant"}`.
     - Expired (`now > expires_at`) -> delete row, `400 {"error":"expired_token"}`.
     - `denied` -> delete/consume row, `400 {"error":"access_denied"}`.
     - `pending`: if polled faster than `poll_interval_sec - 1s`, bump `poll_interval_sec = min(poll_interval_sec + 5, 30)`, update `last_polled_at`, return `400 {"error":"slow_down"}`; else update `last_polled_at`, return `400 {"error":"authorization_pending"}`.
     - `approved`: atomically `UPDATE device_auth_codes SET status = 'consumed', updated_at = ? WHERE id = ? AND status = 'approved'` (`RowsAffected == 0` -> `invalid_grant`), call `TokenService.CreateTokenTx(ctx, tx, row.ClientName, row.ApprovedByUserID)`, commit `tx`, and return `200 OK` `{ "access_token": "ed_...", "token_type": "Bearer", "token_id": 12, "name": "edition-cli (macbook)" }`. Plaintext token never touches SQLite!
3. **`GET /api/auth/device/lookup?code=K7PM-4W9X` (`RequireSession`, rate-limited, `Cache-Control: no-store`):**
   - Normalizes code (uppercase, strips spaces and dashes).
   - Returns `200 OK` `{ "user_code": "K7PM-4W9X", "client_name": "...", "expires_at": "...", "status": "pending" }` or `404` if missing/expired/consumed.
4. **`POST /api/auth/device/approve` (`RequireSession`, rate-limited):**
   - Body: `{ "user_code": "K7PM-4W9X", "approve": true | false }`.
   - Atomically updates `WHERE user_code = ? AND status = 'pending' AND expires_at > ?` to `approved` (with `approved_by_user_id`) or `denied`.
   - Returns `200 OK` `{ "status": "approved" | "denied", "client_name": "..." }` or `404`.

### 5.4 CLI Password Recovery (`cmd/edition/main.go`)
Add `edition reset-password [--username <name>] [--password-stdin]`:
- If `users` is empty, prints a clear error (`"no database user exists; complete first-run setup in the web UI or set EDITION_PASSWORD"`) and exits 1.
- Reads new password (from `--password-stdin` or interactive hidden TTY prompt), validates 8-72 bytes, updates `users.password_hash`, increments `session_version`, prints confirmation with zero password bytes.

---

## 6. Frontend UX, Routing & Service Worker Hygiene (`web/src/...`, `web/public/sw.js`)

### 6.1 Service Worker Security Fix (`web/public/sw.js`)
- Exclude **all** `/api/settings/*` routes from `API_CACHE`: change `sw.js:508-516` to `!url.pathname.startsWith('/api/settings/')` so `GET /api/settings/tokens` and `GET /api/settings/passkeys` are **never** written into CacheStorage.
- Bump `API_CACHE` from `'edition-api-v2'` to `'edition-api-v3'` so `pruneOldCaches()` purges any prior cached settings responses.
- For navigation requests (`request.mode === 'navigate'`): when `url.pathname === '/device'`, do NOT cache the `/device?code=...` URL in `SHELL_CACHE` (pass straight to `fetch(request)` with `/index.html` offline fallback so short-lived device codes never sit in CacheStorage).

### 6.2 Zero-dependency WebAuthn browser helper (`web/src/lib/webauthn.ts`)
- `isPasskeySupported(): boolean` — checks `typeof window !== 'undefined' && window.isSecureContext && typeof window.PublicKeyCredential !== 'undefined' && typeof navigator.credentials?.create === 'function'`.
- `startPasskeyRegistration(optionsJson)` & `startPasskeyLogin(optionsJson)`: pure base64url <-> `Uint8Array` conversion + `navigator.credentials.create/get` serialization compatible with `go-webauthn/webauthn`. Maps `NotAllowedError` -> `"Passkey prompt was cancelled."`.

### 6.3 Top-level Route & Auth State Machine (`web/src/App.tsx`, `web/src/state/readerStore.ts`)
- Track `pathname` in React state inside `App` (`useState(() => window.location.pathname)`) with a `popstate` listener and a `navigate(nextPath: string)` helper that calls `window.history.pushState({}, '', nextPath)` AND updates `pathname` state (so clicking `"Back to Edition"` from `/device` re-renders `<Reader>` cleanly!).
- Track `offerPasskeyEnrollment: boolean` in `readerStore`:
  - Set `true` inside `setup(...)` and `login(...)` ONLY when `isPasskeySupported() && Boolean(status.passkeys_enabled)` (passkey login sets it `false`).
  - Cleared via `dismissPasskeyPrompt()` on `"Not now"` or after successful passkey registration.
- Top-level `App` render order:
  1. `!store.auth` -> Loading screen.
  2. `store.auth.setup_required` -> `<SetupScreen onSetup={store.setup} />`.
  3. `store.auth.auth_enabled && !store.auth.authenticated` -> `<LoginScreen auth={store.auth} onLogin={store.login} onPasskeyLogin={store.loginWithPasskey} />` (preserves `/device?code=...` and `/?share=1...` across login!).
  4. `pathname === '/device'` -> `<DeviceApproveScreen onBack={() => navigate('/')} />` (**sibling to `<Reader>`** — `PasskeyPromptModal` is intentionally NOT shown over `/device`; once the user clicks `"Back to Edition"` and enters `<Reader>`, if `offerPasskeyEnrollment` is still true from a non-passkey login, `PasskeyPromptModal` appears cleanly!).
  5. Otherwise -> `<Reader store={store} />` (which renders `<PasskeyPromptModal>` when `store.offerPasskeyEnrollment` is true!).

### 6.4 Onboarding, Login, Passkey Prompt & Device Approval Components
- **`SetupScreen.tsx`:** Username, Password (min 8 chars), Confirm password, `"Create account"` button; inline validation & error alert.
- **`LoginScreen.tsx`:** Keeps existing `Password` label and `"Sign in"` button (preserving `App.test.tsx:928-940`!). When `isPasskeySupported() && (auth.passkey_count ?? 0) > 0 && auth.passkeys_enabled`, renders primary **"Sign in with Passkey"** button above `"or use your password"`.
- **`PasskeyPromptModal.tsx`:** Offered immediately after any non-passkey login (first-run setup OR password sign-in, even if `passkey_count >= 1` so new devices get enrolled too!). Editable device label prefilled cleanly (e.g. `"Mac"`, `"iPhone"`, `"iPad"`, `"This device"`), **"Add passkey"** + **"Not now"** buttons, Escape dismisses, inline error alert on cancel/failure.
- **`DeviceApproveScreen.tsx`:** Pre-fills `?code=...` and auto-looks up via `GET /api/auth/device/lookup`, or renders 8-char code input + `"Continue"`. Shows client name, formatted code, expiry, **"Approve device"** and **"Deny"** buttons, success/denied confirmation, and `"Back to Edition"` calling `onBack()`.

### 6.5 Settings Modal: Optional 4th `"Account"` Tab (`web/src/components/SettingsModal.tsx`)
- Add `SettingsTab = 'ux' | 'prompts' | 'capture' | 'account'` with `TAB_ACCOUNT_ID` / `PANEL_ACCOUNT_ID`.
- Gate `'account'` tab in `visibleTabs` on `Boolean(onLoadPasskeys || onLogout)` so existing `SettingsModal.test.tsx:368` (which mounts without optional callbacks and asserts no `tablist`) stays 100% compatible!
- Use `px-2 text-[12.5px] whitespace-nowrap` on tab buttons so all 4 tabs (`Reading`, `Prompts`, `Capture`, `Account`) fit on one 44px-tall row at 466px iPhone Duo width without wrapping or overflow.
- Contents of **`Account`** tab:
  1. **Session card:** username, `"Signed in with passkey"` / `"Signed in with password"`, **"Sign out"** (gives mobile/Duo a clean Sign out button!), and **"Sign out everywhere"** (`POST /api/auth/logout-all`).
  2. **Passkeys card:** list (`name`, created, last used, `"Remove"`), plus `"Add passkey"` form; when `!isPasskeySupported()` or `!passkeysEnabled`, disables add and notes `"Passkeys require HTTPS (open Edition over Tailscale HTTPS)."`
  3. **Change password card** (when DB-user mode): Current password, New password, Confirm password, `"Update password"`.

---

## 7. Implementation Waves & Ownership (For DeepSeek 4.1 Flash Subagents)

| Wave | Scope | Owned Paths | Est. Prod LOC |
| --- | --- | --- | --- |
| **Wave 1** | Migration `007`, `go-webauthn/webauthn v0.18.2`, `config` + `compose.yaml`, `AuthService` (users, persistent secret, setup, password login/change, session version), `TokenService.CreateTokenTx`, `AuthManager` (`SessionClaims`, `RequireSession`), `ratelimit.go` (loopback+private XFF trust) | `go.mod`, `go.sum`, `compose.yaml`, `internal/db/migrations/007_auth_passkeys_device_codes.sql`, `internal/db/migrate_test.go`, `cmd/pg2sqlite/main_test.go`, `internal/config/config.go`, `internal/config/config_test.go`, `internal/model/model.go`, `internal/service/auth.go`, `internal/service/auth_test.go`, `internal/service/tokens.go`, `internal/service/tokens_test.go`, `internal/api/auth.go`, `internal/api/auth_test.go`, `internal/api/ratelimit.go`, `internal/api/ratelimit_test.go` | ~450 |
| **Wave 2** | `PasskeyService`, `DeviceAuthService`, HTTP handlers (`handlers_auth.go`, `handlers_passkeys.go`, `handlers_device_auth.go`), `router.go` (`RequireSession`), `app.go` wiring, `cmd/edition` `reset-password` + `main_test.go:testConfig` update | `internal/service/passkeys.go`, `internal/service/passkeys_test.go`, `internal/service/device_auth.go`, `internal/service/device_auth_test.go`, `internal/api/handlers_auth.go`, `internal/api/handlers_passkeys.go`, `internal/api/handlers_device_auth.go`, `internal/api/handlers_auth_test.go`, `internal/api/router.go`, `internal/app/app.go`, `internal/app/app_auth_test.go`, `cmd/edition/main.go`, `cmd/edition/main_test.go` | ~470 |
| **Wave 3** | `web/public/sw.js` security exclusion + cache bump, frontend types/client, `web/src/lib/webauthn.ts`, `readerStore` onboarding/passkey/device state, `SetupScreen`, upgraded `LoginScreen`, `PasskeyPromptModal`, `DeviceApproveScreen`, `SettingsModal` 4th `Account` tab, `App.tsx` pathname routing & wiring | `web/public/sw.js`, `web/src/api/types.ts`, `web/src/api/client.ts`, `web/src/api/client.test.ts`, `web/src/lib/webauthn.ts`, `web/src/lib/webauthn.test.ts`, `web/src/state/readerStore.ts`, `web/src/state/readerStore.test.ts`, `web/src/components/SetupScreen.tsx`, `web/src/components/SetupScreen.test.tsx`, `web/src/components/LoginScreen.tsx`, `web/src/components/LoginScreen.test.tsx`, `web/src/components/PasskeyPromptModal.tsx`, `web/src/components/PasskeyPromptModal.test.tsx`, `web/src/components/DeviceApproveScreen.tsx`, `web/src/components/DeviceApproveScreen.test.tsx`, `web/src/components/SettingsModal.tsx`, `web/src/components/SettingsModal.test.tsx`, `web/src/App.tsx`, `web/src/App.test.tsx` | ~480 |
| **Wave 4** | Dedicated DeepSeek QA/test pass + 2 rounds of read-only DeepSeek 4.1 flash review + backstop review + full Go/Web/Docker gates + Tailscale Serve `:443` HTTPS setup + live Chrome verification (desktop 1280x900 & Duo 466x678) + merge & push | Test files + review fixes + Tailscale Serve `:443` | ~120 |

---

## 8. Required Test Matrix (For DeepSeek Implementers & Testers)

### Backend Security & Auth Flows
1. **First-run onboarding atomicity:** On an empty DB (`AuthDisabled=false`, no env password), `GET /api/auth/status` returns `setup_required: true, authenticated: false` and `GET /api/sidebar` returns `401`. Concurrent `POST /api/auth/setup` calls create exactly 1 user (one `201`, rest `409`), set a valid `auth_method: "password"` cookie, and later setup calls return `409`.
2. **Persistent session secret:** `app.New` with empty `EDITION_SESSION_SECRET` generates and stores `app_settings.session_secret`; a second `app.New` on the same DB accepts cookies minted by the first instance.
3. **Password login, rate limit & session invalidation:** Valid password sets `auth_method: "password"`; invalid returns `401`; rate limiter returns `429` with `Retry-After` and respects `X-Forwarded-For` from loopback AND private Docker bridge IPs (`172.17.0.1`) while ignoring `X-Forwarded-For` from non-private public IPs; `POST /api/auth/password` updates hash & increments `session_version` (invalidating old cookies); `POST /api/auth/logout-all` invalidates all cookies.
4. **Privilege separation (`RequireSession` vs `RequireAuth`):** Valid Bearer token works on `GET /api/stream` and `POST /api/saved`, and returns `403` on `POST /api/auth/device/approve`, `POST /api/auth/passkey/register/begin`, `POST /api/settings/tokens`, `DELETE /api/settings/passkeys/{id}`, and `POST /api/auth/password` when auth is enabled (and passes through when auth is disabled).
5. **Passkeys (WebAuthn):** Real cryptographic WebAuthn registration + login test (signed CBOR/COSE authenticator fixture verified by `go-webauthn/webauthn`, zero mocked business logic): register -> stored & listed without raw public key bytes; replay same `challenge_id` fails; passkey login sets `auth_method: "passkey"` cookie & increments `sign_count` + `last_used_at`; cloned sign-count rejected; deleting passkey blocks login.
6. **RFC 8628 Device Code flow:** `device/start` hashes `device_code` (no plaintext in DB), returns `XXXX-XXXX` & `EDITION_PUBLIC_URL`-based URI; pre-approval poll returns `authorization_pending`; fast poll returns `slow_down`; lookup normalizes case/dashes; `approve: false` -> next poll returns `access_denied`; `approve: true` -> concurrent duplicate polls deliver `ed_...` Bearer token to **at most one** caller (others get `invalid_grant`); issued token works on `GET /api/sidebar` and is revocable via `DELETE /api/settings/tokens/{id}`; expired codes return `expired_token`.
7. **CLI password recovery:** `edition reset-password` updates hash, bumps `session_version`, prints zero password bytes, and errors cleanly when `users` is empty.

### Frontend, Service Worker & Mobile UX
8. **Service Worker hygiene:** Test asserting `web/public/sw.js` excludes `/api/settings/` from `API_CACHE`, bumps `API_CACHE` to `v3`, and never caches `/device?...` in `SHELL_CACHE`.
9. **`webauthn.ts` serialization:** Base64url <-> `Uint8Array` round-trips, creation/assertion serialization, `NotAllowedError` copy, and `isPasskeySupported()` returning `false` on insecure HTTP.
10. **First-run `SetupScreen`:** Validates username/password/confirm, submits `POST /api/auth/setup`, enters `<Reader>`, and immediately opens `PasskeyPromptModal` on secure contexts.
11. **`LoginScreen` & `PasskeyPromptModal`:** Shows **"Sign in with Passkey"** when `passkey_count > 0 && isPasskeySupported()`; Passkey login enters `<Reader>` WITHOUT opening `PasskeyPromptModal`; Password login enters `<Reader>` AND immediately opens `PasskeyPromptModal` (even when `passkey_count > 0`!); on insecure HTTP, `PasskeyPromptModal` stays hidden.
12. **`DeviceApproveScreen` (`/device`):** Preserves `/device?code=K7PM-4W9X` across login, suppresses `PasskeyPromptModal` while on `/device`, looks up code, displays client name, handles Approve/Deny, and `"Back to Edition"` navigates back into `<Reader>` cleanly (triggering pending passkey enrollment prompt after returning if logged in with password).
13. **`SettingsModal` 4-tab layout (`Reading`, `Prompts`, `Capture`, `Account`):** Gates `Account` tab on callbacks (preserving no-tablist test), cycles all 4 tabs with arrow keys, fits `whitespace-nowrap` on 466px mobile, lists/adds/removes passkeys (with HTTPS-required hint when insecure), changes password, and signs out (clearing IndexedDB).

---

## 9. Live Tailscale HTTPS Deployment Plan (Wave 4)

1. Run `tailscale serve --bg --https=443 http://127.0.0.1:8080` on `magic-kingdom` (leaving existing `:8443 -> 127.0.0.1:8771` and `http://magic-kingdom -> 127.0.0.1:6060` untouched).
2. Set `EDITION_PUBLIC_URL=https://magic-kingdom.trout-rigel.ts.net` in `/home/jesse/git/new-feed-reader/.env` and redeploy with `docker compose up -d --build`.
3. Verify `https://magic-kingdom.trout-rigel.ts.net/api/auth/status` returns `setup_required: true, passkeys_enabled: true` and `GET /api/sidebar` returns `401` before onboarding.
4. Leave First-Run Setup ready for Jesse to create his own password and register his Mac/iPhone Duo passkeys (do NOT seed a dummy owner account into Jesse's live DB).
