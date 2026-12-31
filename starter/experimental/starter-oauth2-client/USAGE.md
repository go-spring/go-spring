# starter-oauth2-client Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `provider.go`, `client.go`, `authcode.go`,
`tokensource.go`) and the runnable [examples/basic/](examples/basic/) (smoke: `examples/basic/check.sh`). **Protocol
semantics are [RFC 6749](https://datatracker.ietf.org/doc/html/rfc6749) and the
[x/oauth2 docs](https://pkg.go.dev/golang.org/x/oauth2)** — everything below is go-spring's
increment: binding, beans, discovery, the governance wiring.

**Activation**: two sibling tables. `spring.security.oauth2.client.provider.<id>` yields one
`*Provider` bean per entry; `spring.security.oauth2.client.registration.<id>` yields one
`*Client` bean per entry (exported as `oauth2.TokenSource`). The prefixes name the
implementation and there is no `backend` discriminator; empty tables register nothing.

---

## 1. Complete worked project

The examples/basic/ is this layout: a discoverable stand-in authorization server (:9401) and a protected
resource (:9402) inside its own process, so it needs nothing external:

```
examples/basic/
├── go.mod
├── main.go            # the app: two registrations + the self-check
├── source.go          # governance rule file sources (retry/breaker, live-reloaded)
├── observability.go   # actuator / otel checks
└── conf/
    ├── app.properties
    ├── timeoutretry.properties
    └── breaker.properties
```

**conf/app.properties**:

```properties
spring.security.oauth2.client.provider.corp.issuer-uri=http://127.0.0.1:9401

spring.security.oauth2.client.registration.downstream.provider=corp
spring.security.oauth2.client.registration.downstream.client-id=demo-client
spring.security.oauth2.client.registration.downstream.client-secret=demo-secret
spring.security.oauth2.client.registration.downstream.client-auth-method=basic
spring.security.oauth2.client.registration.downstream.scopes=read,write
spring.security.oauth2.client.registration.downstream.timeout=5s
spring.security.oauth2.client.registration.downstream.token-params.audience=https://api.examples/basic/.com

spring.security.oauth2.client.registration.login.provider=corp
spring.security.oauth2.client.registration.login.client-id=web-client
spring.security.oauth2.client.registration.login.redirect-uri=http://127.0.0.1:9402/callback
spring.security.oauth2.client.registration.login.scopes=openid,profile
```

**main.go** (what the examples/basic/ does):

```go
type Service struct {
    Downstream *StarterOAuth2Client.Client `autowire:"downstream"`
    Tokens     oauth2.TokenSource          `autowire:"downstream"` // the standard interface, same bean
    Login      *StarterOAuth2Client.Client `autowire:"login"`
}

svr := gs.Provide(&Service{}).As[gs.Rooter]()
smoke.Run(func() { runTest(svr.Interface().(*Service)) }, "...")
```

**Verify**: `bash examples/basic/check.sh` (needs docker: the otel profile starts Jaeger for a second run).

---

## 2. Assembly and sequence

### 2.1 Bean lifecycle

```
import starter-oauth2-client
  ├─ gs.Module(OnProperty("...client.provider"))     Validate at binding; discovery at construction
  │     └─ per <id>: Provide(newProvider).Name(<id>).Destroy        bean: *Provider
  └─ gs.Module(OnProperty("...client.registration"))
        └─ per <id>: Provide(newClient).Name(<id>).Destroy.As[oauth2.TokenSource]()
                    └─ the provider argument is injected BY NAME from the entry's provider key (missing = startup failure)
gs.Run()
  ├─ config binding: a provider needs issuer-uri or token-uri; a registration needs provider and client-id
  ├─ bean construction: the Provider resolves its endpoints (issuer-uri → discovery); the Client assembles its transports
  │     (no token yet — lazy; the first request is what hits the token endpoint)
  ├─ request time: the first Token() fetches, afterwards it is cached; refreshed on expiry
  └─ shutdown: Destroy releases the two resilience executors
```

### 2.2 The two labels

| Call | Executor label | Shared by |
|------|---------------|-----------|
| To the provider's token / device endpoints | `oauth2-provider:<provider-id>` | every registration at that provider |
| The registration's business calls (the client `HTTPClient()` returns) | `oauth2:<registration-id>` | nothing; the entry's `timeout` / `retry.*` is its static baseline |

Governance documents key on these two labels. A pushed rule always beats the static baseline.

### 2.3 One client_credentials request, layer by layer

`s.Downstream.HTTPClient().Get(url)`:

1. `oauth2.Transport`: a valid cached token is used as is; otherwise it POSTs the token endpoint
   through the provider's governed client (`client-auth-method` decides Basic header vs body;
   `token-params` joins the body) and caches the result.
2. The request carries `Authorization: Bearer <token>`.
3. `resilience.NewRoundTripper` executes it under the `oauth2:<registration>` policy: timeout,
   breaker, retry, one access-log line + span + metrics per call.
4. `otelhttp` emits the client span (a no-op without starter-otel).

### 2.4 One authorization_code flow

1. `auth := c.BeginAuthorization()` — generates state and verifier; the URL carries the S256
   `code_challenge`. Scopes default to the registration's.
2. Keep `auth` on the user's side (the session); 302 to `auth.URL`.
3. In the callback: `auth.MatchesState(state)` (constant time) or drop it.
4. `tok := c.Exchange(ctx, auth, code)` — with the `code_verifier`; the code is single-use.
5. The caller stores `tok` per user; on expiry `c.Refresh(ctx, tok.RefreshToken)` returns a new pair.

---

## 3. Per-key behavior

### 3.1 provider (6 key groups)

| Key | Type | Default | Behavior | When wrong |
|-----|------|---------|----------|-----------|
| `issuer-uri` | string | — | Reads the discovery document at startup (OIDC → RFC 8414), fills the missing endpoints, checks the document's `issuer` | Unreachable / mismatched → **startup failure** |
| `authorization-uri` | string | — | Explicit authorization endpoint, wins over discovery | — |
| `token-uri` | string | — | Explicit token endpoint; at least one of it and issuer-uri; still empty after discovery → startup failure | A wrong URL surfaces on the first request |
| `device-auth-uri` | string | — | Device authorization endpoint | `DeviceAuth` errors without it |
| `discovery-timeout` | duration | `10s` | Discovery fetch timeout | — |
| `tls.*` | — | off | TLS for calls to the endpoints (`ca-file`, `server-name`, `insecure-skip-verify`) | Private CA without it → discovery fails |

### 3.2 registration

| Key | Type | Default | Behavior | When wrong |
|-----|------|---------|----------|-----------|
| `provider` | string | — | The provider bean name | **Binding-time error**; a missing bean → startup failure |
| `client-id` | string | — | Client identifier | **Binding-time error** |
| `client-secret` | string | — | Empty = public client | Set on a public client → the IdP refuses |
| `client-auth-method` | string | `auto` | `auto` (probe and cache) / `basic` / `post` / `none`; always none without a secret | Mismatch with the IdP → 401 on token fetch |
| `scopes` | []string | — | Every grant's default scopes | Refused by the IdP → the first request errors |
| `redirect-uri` | string | — | The authorization_code callback | Unset → `BeginAuthorization` errors |
| `token-params.<k>` | map | — | Extra parameters on every token request; `Refresh` does not carry them | Wrong parameter → token endpoint error |
| `tls.*` | block | off | Certificate settings for the business calls `HTTPClient()` sends (`enabled`, `ca-file`, `server-name`, `insecure-skip-verify`); the provider's endpoints use the provider's `tls.*` | Private resource server without `tls.enabled=true` + `tls.ca-file` → handshake error on the first business call |
| `timeout` | duration | 0 | Wall-clock bound of the whole business call (one deadline at the executor entry) | 0 = only the caller's ctx bounds it |
| `connect-timeout` / `retry.max-retries` / `retry.backoff` … | — | conservative floor | Static baseline; pushed rules win | — |

### 3.3 client-auth-method vs public client

| Has a secret? | Configured | What is sent |
|---|---|---|
| yes | `auto` | Probe once: Basic header first, body on a 4xx; cached |
| yes | `basic` | Basic header |
| yes | `post` | Body parameters |
| yes | `none` | client_id only (voluntarily downgraded to public) |
| no | anything | client_id only; no application token source |

### The login flow

Enable it with `login-path=/login` on the registration (and make sure the provider has a userinfo endpoint, the scopes include `openid`, and `redirect-uri` carries a path).

```go
gs.Provide(func(login *StarterOAuth2Client.LoginHandler) *gs.HttpServeMux {
    mux := http.NewServeMux()
    mux.Handle("/login", login.Handler())      // /login and the redirect-uri's path (the callback)
    mux.Handle("/callback", login.Handler())
    mux.Handle("/app/", http.StripPrefix("/app", login.Middleware(true)(appMux))) // signed out → 302 /login?rd=…
    mux.HandleFunc("/logout", login.Logout)      // needs the session; login.Handler() supplies one itself
    return &gs.HttpServeMux{Handler: mux}
}, gs.TagArg("login"))
```

| Step | Behavior |
|------|----------|
| `GET /login?rd=/app/x` | Records the attempt in the session (state + PKCE verifier + return URL) and 302s to the provider's authorization endpoint; `rd` accepts only relative paths starting with a single `/`, else `default-target-url` (no open redirect). A signed-in user goes straight to the target |
| Provider callback `redirect-uri?code&state` | Constant-time state check; `Exchange` (with the verifier) → UserInfo for the identity → token and identity stored in the session → `RenewID` (session-fixation defence) → 302 to the return URL |
| `Middleware(true)` | A usable token in the session → the `security.Authentication` (sub / roles→authorities / raw UserInfo claims) goes on the context; none → 302 `/login?rd=<the GET's URL>`; `Middleware(false)` lets anonymous requests through |
| Token expiry | Renewed through the provider when a refresh token exists and written back; otherwise treated as signed out |
| `Logout` | Removes this registration's session attributes; destroys the session outright when nothing else is in it |

Errors: callback without an attempt → 400; state mismatch → 400; provider `error` → 401; token exchange / UserInfo failure → 502.

The default `*session.Manager` (`oauth2-client.session-manager`, `OnMissingBean`): injects a session backend starter's `SessionStore` bean (0..1); with none the session lives in-process, which states "single-instance deployment" the way starter-session-memory does. An application's own `*session.Manager` displaces it.

---

## 4. Verification and drills

```bash
bash examples/basic/check.sh     # asserts: client_credentials, TokenSource cache, composable Transport,
                           # public-client PKCE + Exchange + Refresh, retry recovery, actuator/metrics
cd examples/basic/ && go test ./  # the wiring check
```

Drills:

- **Switch IdP**: change only the provider's `issuer-uri`; both registrations stay as they are.
- **A public client has no token source**: `s.Login.Token()` returns the "public client" error;
  `Transport(next)` returns a transport that refuses every request — nothing unauthenticated is
  ever sent by accident.
- **Breaker**: `breaker.properties` with `services[0].service=oauth2:downstream` fast-fails business
  calls once the error rate crosses the threshold; the token endpoint has its own breaker
  (`oauth2-provider:corp`).
- **Live governance**: edit `max-retries` in `timeoutretry.properties` while running; the next call
  follows it.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Startup: `provider ...: one of issuer-uri or token-uri is required` | The provider has neither | Add one |
| Startup: `issuer ... publishes no discovery document` | Issuer down / wrong URL / TLS | Fix `issuer-uri`; private CA → `tls.ca-file` |
| Startup: `discovery document ... advertises issuer` | issuer-uri and the document disagree | Follow the document's `issuer` |
| Startup: no provider bean found | The registration's `provider` is misspelled | Align it with the provider table's key |
| `BeginAuthorization`: `needs the registration's redirect-uri` | A public client without a callback | Set `redirect-uri` |
| `Token()`: `public client` | The registration has no secret | By design: a public client has no application token source |
| Token fetch 401 | `client-auth-method` disagrees with the IdP | Try `basic`; check the secret |
| The token never refreshes | The IdP returns no `expires_in` | Fix it on the IdP side (always send it) |
| Business calls do not retry | A hand-assembled transport is in use | Use `HTTPClient()` or `Transport(next)` |
| No spans | starter-otel is not imported | Import it |

---

## 6. Design scorecard

| Metric | Value |
|--------|-------|
| Config keys | provider 5 + `tls.*`; registration 6 + `timeout`/`retry.*` + `tls.*` |
| Required | provider: issuer-uri or token-uri; registration: provider, client-id |
| External dependencies for the quickstart | 0 (the otel profile needs docker) |
| Gotchas | 4 |

Decisions (settled):

- **Providers apart from registrations; grants are methods** (2026-12-14): replaces the old
  per-grant prefixes (`spring.oauth2.client` / `spring.oauth2.authcode.instances`), which were a
  source of rework.
- **The token endpoint is governed too** (2026-12-14): the old implementation left token exchanges
  outside governance; closed.
- **The client does not hold user tokens**: a login-flow handler and a per-user TokenStore are
  follow-up work that depends on this round settling first.

Registered gaps (open):

- `Refresh` / `DeviceAuth` do not carry `token-params` (x/oauth2's refresh path takes no options);
  POST yourself if needed.
- The OIDC `id_token` is not surfaced separately (x/oauth2's `Exchange` does not return it); to be
  added together with the login flow.
- The examples/basic/'s second run (otel profile) needs docker for Jaeger.
