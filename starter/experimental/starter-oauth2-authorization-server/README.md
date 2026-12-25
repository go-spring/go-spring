# starter-oauth2-authorization-server

Turns a Go-Spring application into an OAuth2 authorization server — the issuer
counterpart to `starter-oauth2-client` and `starter-oauth2-resourceserver`.

This starter is **Contributor**-shaped: it opens no port, activates only when
`spring.security.oauth2.authorizationserver.enabled=true`, and exports an
`*AuthServer` bean whose `Handler()` the application mounts onto its existing
HTTP server (commonly under `/oauth2`). Importing it without enabling it is
inert.

## Features

- **Six standard endpoints**:
  - `GET /.well-known/oauth-authorization-server` (RFC 8414 metadata, discovered by client and resourceserver)
  - `GET /authorize` (RFC 6749 §4.1 + RFC 7636 PKCE, mandatory for public clients)
  - `POST /token` (`authorization_code`, `client_credentials`, rotating `refresh_token`)
  - `GET /jwks` (RFC 7517 JWK Set; empty set for HMAC)
  - `POST /introspect` (RFC 7662 token introspection, confidential clients only, honors revocations)
  - `POST /revoke` (RFC 7009 token revocation for refresh tokens and access-token `jti`, without leaking ownership)
- **Signing algorithms**: HS256/384/512 (shared secret) or RS*/PS*/ES* (RSA/ECDSA PEM private key, publishing its public half at `/jwks`). Exactly one key source must be configured — fail-fast at startup otherwise.
- **Four container seams** (all wired via DI, no mutable global state):
  - `ClientRegistry` (default `ConfigClientRegistry` under `OnMissingBean`, replaceable by a DB-backed registry)
  - `AuthorizationStore` (default in-memory `MemoryStore` under `OnMissingBean`, replaceable by Redis / SQL for multi-node deployments)
  - `ResourceOwnerAuthenticator` (nullable-injected; absent disables `/authorize` with 503)
  - `TokenCustomizer` (nullable-injected; modifies claims right before signing, e.g. `aud` / `tenant`)

## Quick Start

```properties
spring.security.oauth2.authorizationserver.enabled=true
spring.security.oauth2.authorizationserver.issuer=https://auth.examples/basic/wiring_test.go.com/oauth2
spring.security.oauth2.authorizationserver.secret=example-shared-secret

spring.security.oauth2.authorizationserver.clients.spa.public=true
spring.security.oauth2.authorizationserver.clients.spa.redirect-uris=https://app.examples/basic/wiring_test.go.com/callback
spring.security.oauth2.authorizationserver.clients.spa.scopes=read,write

spring.security.oauth2.authorizationserver.clients.svc.secret=svc-secret
spring.security.oauth2.authorizationserver.clients.svc.grant-types=client_credentials
```

```go
import (
    "net/http"

    "go-spring.org/spring/gs"
    StarterOAuth2AuthorizationServer "go-spring.org/starter-oauth2-authorization-server"
)

func init() {
    // Optional: plug in your user login/session for authorization_code
    gs.Provide(func() StarterOAuth2AuthorizationServer.ResourceOwnerAuthenticator {
        return StarterOAuth2AuthorizationServer.ResourceOwnerAuthenticatorFunc(
            func(r *http.Request) (string, []string, bool) {
                return "alice", []string{"admin"}, true
            },
        )
    }).Name("app.owner")

    // Mount onto the application's HTTP server
    gs.Provide(func(as *StarterOAuth2AuthorizationServer.AuthServer) *gs.HttpServeMux {
        mux := http.NewServeMux()
        mux.Handle("/oauth2/", http.StripPrefix("/oauth2", as.Handler()))
        return &gs.HttpServeMux{Handler: mux}
    })
}
```

## Configuration

Keys: `spring.security.oauth2.authorizationserver.*`

| Property | Default | Meaning |
| --- | --- | --- |
| `enabled` | `false` | Explicit opt-in switch (`true` required to activate) |
| `issuer` | — | Token `iss` claim and base URL advertised in RFC 8414 metadata; empty disables metadata |
| `algorithm` | per key source | Pin a signing algorithm (HS*/RS*/PS*/ES*); incompatible fails startup |
| `secret` | — | Shared HMAC signing secret (mutually exclusive with PEM private key) |
| `private-key` / `private-key-file` | — | RSA/ECDSA PEM private key (inline or file; exactly one key source total) |
| `key-id` | `default` | JWT header `kid` and JWKS key ID |
| `access-token-ttl` | `1h` | Access token lifetime |
| `refresh-token-ttl` | `24h` | Refresh token lifetime |
| `code-ttl` | `1m` | Authorization code lifetime |
| `clients.<id>.secret` | — | Confidential client secret (required when `public=false`) |
| `clients.<id>.public` | `false` | Public client flag (PKCE mandatory) |
| `clients.<id>.redirect-uris` | — | Exact-match redirect URI allow-list (required when `authorization_code` is allowed) |
| `clients.<id>.scopes` | empty (any) | Allowed scopes for this client |
| `clients.<id>.grant-types` | empty (all) | Allowed grants (`authorization_code`, `client_credentials`, `refresh_token`) |

## Usage

Run the self-asserting examples/basic/wiring_test.go (wired end-to-end with `starter-oauth2-resourceserver`):

```bash
cd examples/basic/wiring_test.go
./check.sh
```

## License

Apache License 2.0

## Design notes

* **Contributor, no listener.** The OAuth2 endpoints live alongside your business routes and login/session middleware on the HTTP server you already run.
* **Self-contained engine, DI seams.** Ships no user database and locks in no storage backend: `ClientRegistry` and `AuthorizationStore` use `OnMissingBean` so persistent implementations drop right in; `ResourceOwnerAuthenticator` and `TokenCustomizer` are nullable-injected with zero boilerplate.
* **Metadata aligned with mount path.** `issuer` doubles as the advertised base URL for `/.well-known/oauth-authorization-server`, so external `starter-oauth2-client` and `starter-oauth2-resourceserver` instances auto-discover endpoints from a single `issuer-uri`.
