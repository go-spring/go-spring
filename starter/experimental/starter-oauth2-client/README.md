# starter-oauth2-client

Turns a Go-Spring application into an OAuth2 client. The model follows
Spring Security OAuth2 and has two tables:

- **provider** (`spring.security.oauth2.client.provider.<id>`) — what an
  authorization server is and where its endpoints live. Give it an
  `issuer-uri` and discovery resolves the endpoints once.
- **registration** (`spring.security.oauth2.client.registration.<id>`) — this
  application's identity at one provider. One registration yields one
  `*Client` bean; **the grant is a method on the client, not a kind of
  client**.

Configuration is the enable switch, so importing the starter without
configuration is inert.

## Features

- **The application's own identity** (client_credentials): `Token()` /
  `HTTPClient()` / `Transport(next)`. One cached token per process, fetched
  lazily and refreshed on expiry; `HTTPClient()` attaches the bearer token to
  every request.
- **A user's delegated identity** (one per user — the client itself stores
  nothing; the optional login flow keeps it in the session):
  - `BeginAuthorization()` starts the authorization_code flow with PKCE (S256)
    and a fresh state built into the construction — a URL without its
    verifier cannot be assembled by hand; `Exchange()` redeems, `Refresh()`
    renews.
  - `DeviceAuth()` / `DeviceAccessToken()` run the device authorization grant
    (RFC 8628).
- **The login flow ("Sign in with X")**: setting `login-path` enables it — a `*LoginHandler`
  serves the login path and the callback, reads the user's identity from the provider's
  UserInfo endpoint and keeps it in the session (`cloud/experimental/session`);
  `Middleware(true)` protects pages, redirecting a signed-out request to the login path
  and back to where it was afterwards; an expired token is refreshed; `Logout` signs out.
- **Public clients**: an empty `client-secret` makes the registration a public
  client (a SPA, a native app, a CLI): no application token source, and the
  authorization_code flow always carries PKCE.
- **Governed endpoints**: calls to the provider's token / device endpoints run
  under a resilience executor (breaker, timeout, access log) labelled
  `oauth2-provider:<provider-id>`; business calls are labelled
  `oauth2:<registration-id>` and take a static `timeout` / `retry.*` baseline.
- **A composable authentication layer**: `Transport(next)` only adds the
  token, so it wraps a transport the caller assembles elsewhere (a
  service-discovered route, a custom TLS stack); the `*http.Client` is a
  convenience on top. A `starter-http/client` route cites a registration with
  `spring.http-client.<name>.oauth2=<registration-id>` and gets discovery +
  load balancing + OAuth2 authentication in one entry.
- **The standard seam**: the `*Client` is also exported as an
  `oauth2.TokenSource`, so it drops into anything consuming that interface
  (grpc's oauth2 credentials, an `oauth2.Transport` of the caller's own).
- **Traced end to end**: outbound HTTP goes through `otelhttp` (a no-op
  without starter-otel).

## Quick Start

```properties
# One provider, two registrations
spring.security.oauth2.client.provider.corp.issuer-uri=https://auth.examples/basic/.com
spring.security.oauth2.client.provider.corp.tls.ca-file=/etc/corp/ca.pem

spring.security.oauth2.client.registration.downstream.provider=corp
spring.security.oauth2.client.registration.downstream.client-id=demo-client
spring.security.oauth2.client.registration.downstream.client-secret=demo-secret
spring.security.oauth2.client.registration.downstream.scopes=read,write
spring.security.oauth2.client.registration.downstream.timeout=5s

spring.security.oauth2.client.registration.login.provider=corp
spring.security.oauth2.client.registration.login.client-id=web-client
spring.security.oauth2.client.registration.login.redirect-uri=https://app.examples/basic/.com/callback
```

```go
import (
    StarterOAuth2Client "go-spring.org/starter-oauth2-client"
    "golang.org/x/oauth2"
)

// Two ways to inject: the concrete type, or the standard interface
type Service struct {
    Downstream *StarterOAuth2Client.Client `autowire:"downstream"`
    Tokens     oauth2.TokenSource          `autowire:"downstream"`
    Login      *StarterOAuth2Client.Client `autowire:"login"`
}

// service-to-service
resp, _ := s.Downstream.HTTPClient().Get("https://api.examples/basic/.com/orders")

// user login flow
auth, _ := s.Login.BeginAuthorization()      // redirect URL with PKCE + state
// ... keep auth.State / auth.Verifier in the session, 302 to auth.URL
// ... in the callback: auth.MatchesState(r.URL.Query().Get("state"))
tok, _ := s.Login.Exchange(ctx, auth, code)  // the caller stores it per user
```

## Configuration

### provider: `spring.security.oauth2.client.provider.<id>.*`

| Property | Default | Meaning |
| --- | --- | --- |
| `issuer-uri` | — | Issuer identifier; resolves the endpoints through discovery (OIDC, then RFC 8414) and checks the document's `issuer` |
| `authorization-uri` | — | Authorization endpoint; an explicit value wins over discovery |
| `token-uri` | — | Token endpoint; at least one of it and `issuer-uri` is required |
| `device-auth-uri` | — | Device authorization endpoint |
| `discovery-timeout` | `10s` | Startup discovery fetch timeout |
| `tls.*` | off | Certificate settings for calls to the endpoints (`ca-file`, `server-name`, `insecure-skip-verify`) |

### registration: `spring.security.oauth2.client.registration.<id>.*`

| Property | Default | Meaning |
| --- | --- | --- |
| `provider` | — | The provider id this registration is at (required) |
| `client-id` | — | Client identifier (required) |
| `client-secret` | — | Empty = public client |
| `client-auth-method` | `auto` | `auto` / `basic` / `post` / `none` |
| `scopes` | — | Default scopes requested by every grant |
| `redirect-uri` | — | The authorization_code callback URL |
| `login-path` | — | Non-empty enables the login flow: this path starts it, the path of `redirect-uri` is the callback |
| `default-target-url` | `/` | Where to land after sign-in when no return URL was given |
| `tls.*` | off | Certificate settings for the business calls the client's `HTTPClient()` sends (`ca-file`, `server-name`, `insecure-skip-verify`); the provider's endpoints use the provider's `tls.*` |
| `token-params.<k>` | — | Extra parameters on every token request (Auth0 `audience`, Azure `resource`) |
| `timeout` / `connect-timeout` / `retry.*` | — | Static timeout/retry baseline for business calls; pushed governance rules win |

### Login: `spring.security.oauth2.client.login.*` (the default session manager; an application's own `*session.Manager` displaces it under `OnMissingBean`)

| Property | Default | Meaning |
| --- | --- | --- |
| `cookie-name` | `SESSION` | The session cookie's name |
| `idle-timeout` | `30m` | Idle session expiry (sliding) |
| `secure` | `false` | Send the cookie over HTTPS only; on in production |
| `same-site` | `lax` | `lax` / `strict` / `none` (`none` requires `secure`) |

## Usage

```bash
cd examples/basic/
./check.sh
```

## License

Apache License 2.0

## Design notes

* **Providers apart from registrations.** Several client_ids against one IdP is the norm; its endpoints are written once and discovered once. One indirection key (`provider=`) buys "switch IdP, change one line".
* **The registration is the bean; grants are methods.** No per-grant prefixes or bean shapes: one identity, four uses.
* **Whose token it is belongs to the caller.** The application's own token is cached in process; a user's token belongs to a session / per-user store, and the client only starts and redeems the flow — the same way the user database on the authorization-server side is not the framework's to hold.
* **The token endpoint is governed too.** The client the library reads from the context is the governed one, so token exchanges no longer bypass the breaker and the access log.
