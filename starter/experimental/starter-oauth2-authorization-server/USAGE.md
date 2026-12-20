# starter-oauth2-authorization-server Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the source (`starter.go`, `config.go`, `store.go`, `token.go`, `pkce.go`, `server.go`)
and the runnable [examples/basic/wiring_test.go/](examples/basic/wiring_test.go/) (smoke: `examples/basic/wiring_test.go/check.sh`). **Protocol semantics are
[RFC 6749](https://datatracker.ietf.org/doc/html/rfc6749),
[RFC 7636](https://datatracker.ietf.org/doc/html/rfc7636),
[RFC 7662](https://datatracker.ietf.org/doc/html/rfc7662),
[RFC 7009](https://datatracker.ietf.org/doc/html/rfc7009) and
[RFC 8414](https://datatracker.ietf.org/doc/html/rfc8414)** — everything below is go-spring's
increment: wiring, seams, fail-fast checks and troubleshooting.

**Activation**: requires `spring.security.oauth2.authorizationserver.enabled=true` and exactly
one signing key (`secret`, `private-key`, or `private-key-file`). Importing without enabling it
registers no beans.

---

## 1. Complete worked project

The examples/basic/wiring_test.go runs both the authorization server (`/oauth2/*`) and a resource server (`/api/*`,
verified by `starter-oauth2-resourceserver`) in one process with zero external dependencies:

```
examples/basic/wiring_test.go/
├── go.mod
├── main.go            # provides ResourceOwnerAuthenticator / TokenCustomizer, mounts Handler()
├── wiring_test.go     # millisecond wiring check
└── conf/
    └── app.properties
```

Run `bash examples/basic/wiring_test.go/check.sh`. It self-asserts:
1. Public client `authorization_code + PKCE (S256)` minting access + refresh tokens.
2. `TokenCustomizer` stamping `aud=orders-api`, verified by `starter-oauth2-resourceserver`.
3. `refresh_token` rotation and rejection of replaying the rotated token.
4. `client_credentials` minting an access token (no refresh token).
5. `/introspect` active -> `/revoke` -> `/introspect` immediately `"active": false`.
6. PKCE mismatch rejection, `/jwks`, RFC 8414 metadata document, and CSRF middleware.

---

## 2. Assembly and the four seams

```
import starter-oauth2-authorization-server
  ├─ [enabled & OnMissingBean[AuthorizationStore]] → Provide(NewMemoryStore).Name("oauth2-authorization-server.store")
  ├─ [enabled & OnMissingBean[ClientRegistry]]     → Provide(NewConfigClientRegistry).Name("oauth2-authorization-server.clients")
  └─ [enabled]                                     → Provide(NewAuthServer).Name("oauth2-authorization-server")
        ├─ clients:    ClientRegistry               (required, default ConfigClientRegistry)
        ├─ store:      AuthorizationStore           (required, default MemoryStore)
        ├─ owner:      ResourceOwnerAuthenticator   (nullable "?", absent => /authorize returns 503)
        └─ customizer: TokenCustomizer              (nullable "?", absent => standard claims only)
```

- **Custom client registry**: provide a bean exporting `ClientRegistry`; the default `ConfigClientRegistry` yields via `OnMissingBean`.
- **Shared token store (multi-node)**: provide a bean exporting `AuthorizationStore` (Redis/SQL); the default `MemoryStore` yields via `OnMissingBean`.
- **Resource-owner login**: provide a constructor returning `ResourceOwnerAuthenticator` (wrap `ResourceOwnerAuthenticatorFunc` in a constructor function — passing a function directly to `gs.Provide` is interpreted as a bean constructor).
- **Custom claims**: provide a constructor returning `TokenCustomizer` (e.g. `TokenCustomizerFunc`) to stamp `aud`, tenant IDs, etc. right before signing.

---

## 3. Endpoints and security discipline

| Endpoint | Method | Client auth | Notes |
| --- | --- | --- | --- |
| `/.well-known/oauth-authorization-server` | GET | none | Derived from `issuer`; returns 404 when `issuer` is empty |
| `/authorize` | GET | none (allow-list) | Validates `client_id` and exact `redirect_uri` (no open redirects); PKCE required for public clients |
| `/token` | POST | Basic or form | `authorization_code` (single-use + PKCE), `client_credentials` (confidential only), `refresh_token` (rotation + scope narrowing) |
| `/jwks` | GET | none | Asymmetric public JWK (`kid`/`use`/`alg`); empty set for HMAC |
| `/introspect` | POST | confidential only | Verifies JWT signature/expiry/`IsAccessRevoked` and `LookupRefresh`; invalid/expired/revoked all return 200 `{"active":false}` |
| `/revoke` | POST | confidential or public | Revokes only tokens belonging to the authenticated `client_id`; unknown/foreign tokens still return 200 (RFC 7009) |

---

## 4. Troubleshooting

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| Startup: `no signing key configured` / `multiple signing keys configured` | Not exactly one of `secret`, `private-key`, `private-key-file` | Keep exactly one signing key |
| Startup: `a confidential client requires a secret` | `clients.<id>` has `public=false` and empty `secret` | Add `secret` or set `public=true` |
| Startup: `authorization_code clients require at least one redirect-uri` | `authorization_code` allowed without `redirect-uris` | Set `redirect-uris` or restrict `grant-types` to `client_credentials` |
| `/authorize` returns 503 | No `ResourceOwnerAuthenticator` bean registered | Provide a constructor returning `ResourceOwnerAuthenticator` |
| Panic passing `ResourceOwnerAuthenticatorFunc(...)` directly to `gs.Provide` | `gs.Provide` treats functions as constructors | Wrap in `func() ResourceOwnerAuthenticator { return ... }` |
| Same-process resourceserver with `issuer-uri` fails with connection refused | Discovery runs eagerly at startup before this process listens | Use shared `secret` or asymmetric key + lazy `jwk-set-uri` in-process; external resource servers use `issuer-uri` |
| Intermittent `invalid_grant` behind a load balancer | Default `MemoryStore` is single-node | Provide a shared (Redis/SQL) `AuthorizationStore` bean |

---

## 5. Design scorecard

| Metric | Value |
| --- | --- |
| Config keys | 9 server + `enabled` + 5 per client |
| Required | `enabled=true` + exactly one signing key |
| External dependencies (quickstart) | 0 |
| Container seams | 4 (2 `OnMissingBean` defaults + 2 `?` optional extensions) |

Scope boundaries (explicit):
- Supports `authorization_code` (with PKCE), `client_credentials`, `refresh_token`, RFC 8414 metadata, RFC 7662 introspection and RFC 7009 revocation.
- Does not include a server-side device-code flow, DPoP, mTLS client auth, a user store/login UI, or per-endpoint brute-force rate limiting (delegate to inbound governance or gateway).
