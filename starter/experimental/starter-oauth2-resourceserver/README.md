# starter-oauth2-resourceserver

Turns a Go-Spring application into an OAuth2 resource server: it verifies
incoming JWT bearer tokens against a trusted issuer and exposes the result
behind the framework-neutral `security.TokenValidator` seam from
`go-spring.org/cloud/security`.

Two tables, one `security.TokenValidator` bean per entry (named after the
entry) — the prefix names the implementation, there is no `backend`
discriminator, and configuration is the enable switch:

- `spring.security.oauth2.resourceserver.jwt.<name>` — self-contained JWTs,
  verified locally.
- `spring.security.oauth2.resourceserver.opaque-token.<name>` — opaque tokens,
  taken back to the authorization server's RFC 7662 introspection endpoint.

Which format a token takes is the authorization server's decision, not the
resource server's; one application can hold both tables and pick a validator
per route.

This is the repository's single JWT verification implementation; it replaces
the two heavily overlapping modules `starter-oauth2-resource-server` and
`starter-security-jwt`.

## Features

- **JWT signature verification** — RS256/RS384/RS512, ES256/ES384/ES512,
  PS256/PS384/PS512 and HS256/HS384/HS512, using `golang-jwt/jwt/v5`.
- **Standard claim validation** — `exp`/`nbf` (with clock-skew leeway), and
  `iss`/`aud` when configured.
- **Four key sources** (exactly one per instance, fail-fast otherwise):
  - `issuer-uri` — resolved at startup from the issuer's discovery document
    (OIDC `/.well-known/openid-configuration`, then the RFC 8414
    `/.well-known/oauth-authorization-server`) to a JWKS endpoint, checking
    that the document's `issuer` matches; it also pins the expected `iss`.
  - `jwk-set-uri` — the JWKS endpoint directly, for issuers that publish no
    discovery document.
  - `public-key` / `public-key-file` — a static RSA/ECDSA PEM.
  - `secret` — a shared HMAC secret.
- **Lazy remote keys** — for `jwk-set-uri`, the JWKS is fetched on the first
  validation, so a JWKS endpoint in this same process cannot deadlock startup;
  an `issuer-uri` entry still needs its issuer serving at construction, because
  the discovery document is read there. Keys refresh on `jwks-refresh`, and an
  unknown `kid` triggers a reload (at most once per second) to absorb key
  rotation.
- **Algorithm-confusion hardening** — HMAC is never accepted for an asymmetric
  key source; `algorithm` optionally pins one algorithm.
- **Authority mapping** — `scope` and `roles` claims (string or array) are
  flattened into `Authentication.Authorities` for `security.Authorize` /
  `security.Require`.
- **Opaque tokens (RFC 7662)** — `introspection-uri` plus
  `client-id`/`client-secret`, `aud` checking and an optional cache of
  positive answers (`cache-ttl`, 0 by default: ask every time, so a
  revocation takes effect at once). The introspection endpoint is not
  contacted at startup, so a briefly unavailable authorization server does
  not block the resource server from starting.

## Quick Start

```properties
spring.security.oauth2.resourceserver.jwt.api.issuer-uri=https://auth.examples/basic/.com
spring.security.oauth2.resourceserver.jwt.api.audiences=orders-api
```

```go
import (
    "go-spring.org/cloud/security"
    "go-spring.org/spring/gs"

    _ "go-spring.org/starter-oauth2-resourceserver"
)

func init() {
    gs.Provide(func(v security.TokenValidator) *gs.HttpServeMux {
        mux := http.NewServeMux()
        mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
            a, _ := security.FromContext(r.Context())
            fmt.Fprintf(w, "hello %s", a.Principal.Subject)
        })
        return &gs.HttpServeMux{
            // required=true: no token is a 401; false passes the request on
            // for a method-level guard to decide
            Handler: StarterHTTPServer.Authenticate(v, true)(mux),
        }
    }, gs.TagArg("api"))
}
```

## Configuration

Keys: `spring.security.oauth2.resourceserver.jwt.<name>.*`

| Property | Default | Meaning |
| --- | --- | --- |
| `issuer-uri` | — | Issuer identifier; resolves the JWKS endpoint through discovery and pins the expected `iss` |
| `jwk-set-uri` | — | A JWKS endpoint, without discovery |
| `issuer` | — | Overrides the expected `iss` claim |
| `public-key` / `public-key-file` | — | Static RSA/ECDSA public key (PEM) |
| `secret` | — | Shared HMAC secret |
| `audiences` | — | Acceptable `aud` values (any one matches) |
| `algorithm` | compatible set | Pin a single signing algorithm |
| `jwks-refresh` | `15m` | JWKS cache refresh interval |
| `jwks-timeout` | `10s` | Discovery/JWKS fetch timeout |
| `scope-claim` / `roles-claim` | `scope` / `roles` | Claim names mapped to authorities |
| `leeway` | `0` | Clock-skew tolerance for `exp`/`nbf`/`iat` |
| `tls.*` | off | Certificate settings for the discovery/JWKS fetches (`ca-file`, `server-name`, `insecure-skip-verify`) |

Opaque tokens: `spring.security.oauth2.resourceserver.opaque-token.<name>.*`

| Property | Default | Meaning |
| --- | --- | --- |
| `introspection-uri` | — | The RFC 7662 introspection endpoint (required) |
| `client-id` | — | This resource server's client identity at that endpoint (required) |
| `client-secret` | — | Client secret; empty sends `client_id` only |
| `client-auth-method` | `basic` | `basic` / `post` / `none` |
| `audiences` | — | Acceptable `aud` values (any one matches) |
| `subject-claim` / `scope-claim` / `roles-claim` | `sub` / `scope` / `roles` | Members mapped to identity and authorities |
| `cache-ttl` | `0` | How long a positive introspection is reused; 0 = ask every time. Negative answers are never cached |
| `timeout` | `3s` | Per-introspection timeout (it sits on the request path) |
| `tls.*` | off | Certificate settings for calls to the introspection endpoint |

There is no `required`-style knob: whether a missing token is a 401 or a
pass-through belongs to the middleware the entry is composed with
(`Authenticate(v, required)`), not to the validator.

## Usage

Run the examples/basic/:

```bash
cd examples/basic/
./check.sh
```

## License

Apache License 2.0

## Design notes

* **A validator, not a middleware stack.** The starter contributes one `security.TokenValidator`; 401-vs-pass-through and authority checks belong to `starter-http/server`'s `Authenticate`/`Authorize`, composed on your own mux.
* **Discovery is eager, keys are lazy.** The `issuer-uri` discovery document is read at bean construction — a wrong issuer surfaces at startup instead of as a production 401 hunt; the JWKS itself is fetched on first use, so a briefly unavailable JWKS endpoint does not block startup and a same-process `jwk-set-uri` endpoint cannot deadlock it; an `issuer-uri` still requires its issuer serving at construction, for the discovery document.
* **Key rotation needs no restart.** Keys are cached for `jwks-refresh`; an unknown `kid` triggers one reload (at most one per second), and a failed refresh keeps serving the cached keys with a warning, so a short IdP blip does not become a spike of rejections.
* **One implementation.** JWT verification has a single owner; "just a shared secret, no OAuth2" is its `secret` source, not a separate starter.
