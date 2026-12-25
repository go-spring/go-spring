# security

[English](README.md) | [中文](README_CN.md)

`security` is a framework-agnostic, zero-dependency authentication and
authorization abstraction — the Spring Security equivalent expressed in Go
idioms rather than a port of its filter-chain machinery. It answers two
questions for a resource server: **who is the caller?** (`Authentication` on
the request context) and **may this caller do this?** (`HasAnyAuthority`,
`Require`).

Token verification itself is pluggable: a starter implements the single
`TokenValidator` interface and contributes it as a container bean; a
server-family middleware takes that validator, validates the incoming
credential, and attaches the resulting identity to the context for downstream
guards.

## Quick Start

Import path: `go-spring.org/cloud/security`.

A complete, runnable version of this walkthrough lives in
[`examples/basic/wiring_test.go/`](examples/basic/wiring_test.go/) (`go run ./examples/basic/wiring_test.go`, or `./examples/basic/wiring_test.go/check.sh`).

### 1. Verifying a credential: the `TokenValidator` seam

Implement the one method: given a raw token, return the identity it represents,
or a non-nil error for any credential you cannot vouch for.

```go
type jwtValidator struct{ /* keys, issuer, ... */ }

func (v *jwtValidator) Validate(ctx context.Context, token string) (*security.Authentication, error) {
    claims, err := v.verify(ctx, token) // your verification + claims type
    if err != nil {
        return nil, err
    }
    return &security.Authentication{
        Principal:     security.Principal{Subject: claims.Subject, Claims: claims.Raw},
        Token:         token,
        Authenticated: true,
        Authorities:   claims.Roles, // flattened scopes/roles, your naming convention
    }, nil
}
```

A starter contributes a concrete validator as a container bean (for examples/basic/wiring_test.go
`starter-oauth2-resourceserver`); which validator a resource server uses is a wiring
decision, not a name-keyed lookup here.

### 2. Attaching the identity to a request

Each server family ships its own middleware, in its own idiom, on top of this
identity model — nothing to install from this package. The shell validates
through the `TokenValidator` it was wired with and puts the result on the
request context:

```go
import httpsvr "go-spring.org/starter-http-server"

chain := httpsvr.Chain(
    httpsvr.Authenticate(validator, true), // required=true: no token -> 401
    httpsvr.Authorize("orders:read"),      // route-level gate
)
http.ListenAndServe(":8080", chain(mux))
```

Downstream code reads the caller back with `FromContext`:

```go
auth, _ := security.FromContext(r.Context()) // auth may be nil / unauthenticated
if auth.HasAnyAuthority("orders:read") {     // predicates are nil-safe
    _ = auth.Principal.Subject               // fields are not: guard first
}
```

### 3. Gating a method

`Require` is an upfront check — the `@PreAuthorize` equivalent. Call it at the
top of the method; it reads the identity from the context and returns a
sentinel the caller maps to a status:

```go
if err := security.Require(ctx, "orders:write"); err != nil {
    switch {
    case errors.Is(err, security.ErrUnauthenticated): // 401: no verified identity
    case errors.Is(err, security.ErrForbidden):       // 403: authenticated, lacked the authority
    }
}
```

With no authorities, `Require(ctx)` degrades to "an authenticated caller is
required". It is an ordinary function: it never wraps the business call, and
there is deliberately no shared interceptor-chain protocol — the guard is a
statement at the top of the method.

## What's in the package

- **Identity model.** `Principal{Subject, Claims}` and
  `Authentication{Principal, Token, Authenticated, Authorities}`, with
  `HasAuthority` / `HasAnyAuthority` / `HasAllAuthorities`.
- **`TokenValidator`** — the single seam a starter or app implements to plug in
  JWT verification, opaque-token introspection, etc. **`ValidatorFunc`** adapts a
  plain function to it (the `http.HandlerFunc` idiom) for state-free verifiers.
- **`Require(ctx, authorities...)`** — the method-level upfront guard.
- **`WithAuthentication` / `FromContext`** — context propagation, keyed by an
  unexported type so nothing else collides.
- **Shared pure helpers** so per-family middleware cannot drift:
  `ParseBearerToken`, `BearerChallenge` (the `WWW-Authenticate` value, with the
  `BearerError*` codes), `DefaultSafeMethods`, `NewCSRFToken` /
  `MatchCSRFToken` (constant-time compare), `DefaultCSRFCookieName` /
  `DefaultCSRFHeaderName`.
- **Error sentinels** `ErrUnauthenticated` (→ 401) and `ErrForbidden` (→ 403).
- **`Guard`** — the management-port guard shared by the actuator, pprof and
  admin-ui server starters; it lives here in `cloud/security` (the old
  `stdlib/httpauth` package was removed). Its loopback helper `IsLoopback`
  lives in `stdlib/netutil`.
- **`TLSConfig`** — the shared `tls.*` property block every TLS-speaking
  starter embeds; see the next section.

## TLS: the shared `tls.*` block

`TLSConfig` is the shared TLS configuration used by every Go-Spring starter
that terminates or dials TLS (redis, gorm dialects, kafka, nats, mqtt, grpc,
gin, gateway, neo4j, cassandra, registry/lock backends, ...). It lives here in
`cloud/security` — the standalone `cloud/tlsconf` package was folded in and
removed. It binds the
off-by-default `tls.*` property block to a `*tls.Config`, loading the key
pair and CA bundle from disk when provided.

Embed it under a `tls` key; the bound properties then read as `tls.*` under
the starter's own config prefix — `spring.redis.main.tls.enabled`
on a multi-instance client starter, `spring.gin.tls.enabled` on a server
starter:

```go
type Config struct {
    ...
    TLS security.TLSConfig `value:"${tls}"`
}
```

| Property | Default | Meaning |
|---|---|---|
| `tls.enabled` | `false` | Turn TLS on; never negotiated unless asked. |
| `tls.cert-file` / `tls.key-file` | empty | PEM key pair this side presents. |
| `tls.ca-file` | empty | CA bundle (PEM) to verify the peer. Empty = host root set. |
| `tls.server-name` | empty | Override the name checked against the peer cert (dial-by-IP, discovery labels). |
| `tls.insecure-skip-verify` | `false` | Disable verification. Local testing only. |

The config surface is shared across 20+ starters, so the semantics are too:
an operator moving between redis, kafka, and grpc finds the same knobs
behaving the same way.

- **`BuildClient()`** returns a client-side `*tls.Config`, or `(nil, nil)`
  when disabled — every client library accepts a nil config as "no TLS", so
  starters pass the result straight through. `ca-file` sets `RootCAs`; on the
  client it is always just the root set, never an mTLS trigger.
- **`BuildServer()`** returns a server-side `*tls.Config` with three server
  differences: a key pair is required (rejected at build time otherwise);
  `ca-file` is the bundle trusted to sign **client** certificates and turns
  on `RequireAndVerifyClientCert` (mTLS); `server-name` and
  `insecure-skip-verify` are client-side knobs and are ignored.

Errors carry a `tls:` prefix (the builders do not know which component they
serve); wrap with `errutil.Explain(err, "redis: ...")` for a
component-specific one.

## Where the HTTP middleware lives

This package deliberately ships no HTTP middleware: each server family installs
its own, in its own idiom, on top of the shared identity model — stdlib
`http.Handler` decorators in `starter-http-server`; gin and echo applications
wrap the same primitives in `gin.HandlerFunc` / `echo.MiddlewareFunc` themselves
(`starter-luohua/examples/basic/wiring_test.go/security_gin.go` is a worked examples/basic/wiring_test.go). CORS is
likewise each family's own concern (`starter-http-server` ships one; gin uses
`gin-contrib/cors`, echo its built-in).

A new server family follows the same rule: write a thin shell in the family's
own idiom on top of this identity model, and parse tokens / compare CSRF
through the shared pure helpers (`ParseBearerToken`, `MatchCSRFToken`, ...)
rather than copying the logic. The hertz shell is not written yet.

## Design

### Responsibilities & boundaries

- Two questions only: **who is the caller**, and **may they do this**.
- Not the crypto library. `TokenValidator` is the seam; JWT / opaque-token /
  session-cookie implementations live in starters or the calling app.
- Not a session library (see `cloud/experimental/session`), not an OAuth2 authorization
  server (see `starter-oauth2-authorization-server`).
- The single home of the security primitives — `Authentication` /
  `TokenValidator` / CSRF / `TLSConfig` / `Guard`. Do not split them into new
  `xxconf`-style concatenated packages; a new shared capability folds into an
  existing single-word package.
- HTTP middleware, route-level `Authorize`, and CORS stay with each server
  family; only the security-sensitive logic those shells share is exposed here
  as pure helpers, so behavior cannot drift between families. The method-level
  `Require` lives here — the same authority set, two gates: a route gate in the
  server's idiom, an upfront check at the top of the method.

### Constraints (do not break)

- **`Authentication` methods are nil-safe** and `!Authenticated` always returns
  false. Downstream code may call `HasAnyAuthority` on the value fetched from
  `FromContext` without a nil guard; do not add fields that break this.
- **`Authenticate(v, required=false)`** (in every family shell) must let the
  request through with no `Authentication` attached when the token is absent —
  the "authority decision deferred to a later filter" case. An **invalid**
  token always yields 401; a missing token only 401s when `required=true`.
- **A validator that returns no error must return a verified identity.** The
  shells fail closed on a nil or `Authenticated=false` result, so the contract's
  "error, never a fake identity" clause is enforced rather than merely documented.
- **CORS wildcard vs credentials**: with `AllowCredentials=true`, do not emit
  `Access-Control-Allow-Origin: *` — the spec forbids it. Echo the concrete
  origin instead, and add `Vary: Origin`.
- **CSRF is double-submit-cookie**: server-side state-free. Safe methods seed
  the cookie; unsafe methods must echo the cookie in the header via
  `MatchCSRFToken` (constant-time). It is orthogonal to bearer-token APIs,
  which are not CSRF-prone; do not force it on APIs.
- **Never accept HMAC on an asymmetric-key configuration** in `TokenValidator`
  implementations (algorithm-confusion defence). This invariant lives in the
  starter, not here, but is called out because building a validator without it
  is a well-known footgun.

### Trade-offs / alternatives rejected

- **No shared HTTP middleware protocol.** A shared
  `func(http.Handler) http.Handler` layer fit only net/http and forced
  gin/echo through adapters (hertz not at all); it was removed in favor of
  per-family shells. The cost of duplicated shells is bounded by sharing the
  pure helpers and the identity model; the win is that each family reads
  natively.
- **No Spring Security filter registry.** Ordering is the shell's chain order;
  reasoning is explicit and there is no invisible priority system.
- **No driver registry for validators.** Validators are contributed as
  container beans by starters; a middleware takes the `TokenValidator` value it
  was wired with and validates each request through it — no name-keyed global
  lookup at request or wiring time.
- **No annotation scanning.** `@PreAuthorize` is replaced by the explicit
  `security.Require(ctx, ...)` upfront check.

A JWT resource-server starter (`starter-oauth2-resourceserver`) contributes a
concrete `TokenValidator`; an authorization server starter (`starter-oauth2-authorization-server`)
issues the tokens the middleware verifies.
