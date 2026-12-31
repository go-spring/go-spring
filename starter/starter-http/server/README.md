# starter-http/server

[English](README.md) | [中文](README_CN.md)

Runs a `net/http` server inside a Go-Spring application: one server per configured entry. The
starter decides which servers exist, where they listen and how they time out; the application's
`Server` bean builds each server and registers its routes and middleware. The same package
ships the `net/http` security middleware family — bearer authentication, authority checks,
CORS and CSRF on top of the shared identity model in
[`cloud/security`](../../../cloud/security) — and the inbound governance filter. Design notes live
in the package docs (`go doc go-spring.org/starter-http/server`).

A process that configures no entry opens no port. The zero-config path is
`gs.ListenAndServe(addr, h)`: `gs.Run` plus one plain `net/http` server, with no property,
TLS or middleware; those live here.

## Quick start

```go
type apiServer struct{ v security.TokenValidator }

func (s *apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
	instance, err := StarterHTTPServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	instance.ServeMux.Handle("/api/me", StarterHTTPServer.Chain(
		StarterHTTPServer.Authenticate(s.v, true),
		StarterHTTPServer.Authorize("orders:read"),
	)(http.HandlerFunc(me)))
	return instance, nil
}

func init() {
	gs.Provide(func(v security.TokenValidator) StarterHTTPServer.Server { return &apiServer{v} }).Name("api")
}
```

```properties
spring.http.api.addr=127.0.0.1:9090
```

## Configuration

### `spring.http.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.http.<name>.addr` | — (required) | listen address; the server does not exist without it |
| `spring.http.<name>.read-timeout` | `5s` | HTTP read timeout (also bounds header reads) |
| `spring.http.<name>.write-timeout` | `5s` | HTTP write timeout |
| `spring.http.<name>.idle-timeout` | `60s` | idle keep-alive timeout |
| `spring.http.<name>.tls.enabled` | `false` | serve HTTPS |
| `spring.http.<name>.tls.cert-file` | | server certificate |
| `spring.http.<name>.tls.key-file` | | server private key |
| `spring.http.<name>.tls.ca-file` | | trusted client CA; when set, client certificates are required (mTLS) |

The server bean is named `<name>`.

## Building the server

`Server` is the only code seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once per entry with the entry's name and `Config`, and returns the server
ready to serve; the starter wraps it as the entry's `ServerStarter`, which owns the
lifecycle. Every entry `spring.http.<name>` requires exactly one `Server` bean, named
`<name>`; an entry without one fails construction. There is no selection key. The bundled
`NewInstance` — the standard assembly of an empty `http.ServeMux`, an `http.Server`
configured from `Config` and TLS — is not registered as a bean; an application's `Server`
bean calls it inside `Build` and registers routes on what comes back. Because `Server` is
a bean type, it injects whatever the routes need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then register routes on `Instance.ServeMux`
  and wrap `Instance.HTTPServer.Handler` with middleware. This is the quick-start shape.
- **REPLACE.** Build the `Instance` your own way — your own `http.ServeMux`, your own
  `*http.Server`, a wrapped listener — and return it from your `Server` bean. You own what
  the standard assembly would have done; the lifecycle stays with the starter (`Run` binds
  before the ready signal, `Stop` drains).

Per-server differences live in `Config`; a server with different routes is a different
`Server` bean. Never branch on `name` inside a `Server` bean —
`scripts/check-driver-name.sh` rejects it.

## Middleware

`Middleware` wraps one `http.Handler` in another. The filters below compose with `Chain`,
and the result goes on `Instance.HTTPServer.Handler`:

```go
instance.HTTPServer.Handler = StarterHTTPServer.Chain(
	StarterHTTPServer.CORS(corsCfg),
	StarterHTTPServer.Authenticate(v, true),
	StarterHTTPServer.Authorize("orders:read"),
)(instance.ServeMux)
```

| Middleware | What it does |
| --- | --- |
| `Chain(ms...)` | Composes middlewares, outermost-first |
| `Authenticate(v, required)` | Verifies the bearer token via `security.TokenValidator`, attaches the `Authentication` to the request context |
| `Authorize(authorities...)` | Gates a route on authorities (401 anonymous / 403 lacking) |
| `CORS(cfg)` | Adds `Access-Control-Allow-*` headers, answers preflights |
| `CSRF(cfg)` | Double-submit-cookie CSRF defence for browser flows |
| `ServerPolicy(label, rt) (Middleware, error)` | Inbound admission, and the request's span, metrics and access log; see Observability |

The canonical order is `Chain(CORS, CSRF, Authenticate, Authorize)`, so a caller is
identified before an authority decision. For a check inside a service method, use
`security.Require` from `cloud/security`.

## Observability

A request's signals come from `ServerPolicy`: the middleware declares what the request is,
and the resilience emitter produces the signals from that declaration. `rt` is the
`*inbound.Runtime` bean the `Server` bean receives in `Build`; `label` is the governance
service label this server is addressed as, for examples/basic/ `http-server::9090`.

One request produces:

- a server span named `<METHOD> <route>` — the matched `ServeMux` pattern when the middleware
  runs inside a mux route, else the concrete URL path — carrying `http.request.method`,
  `url.path` and, on exit, `http.response.status_code` plus `status`;
- `http.server.request.duration` (Float64Histogram, seconds) and
  `http.server.active_requests` (Int64UpDownCounter), labelled `http.request.method`,
  `http.response.status_code` and `status`;
- one access-log line, tag `_app_http_server_access`
  (`log.RegisterAppTag("http_server", "access")`), carrying `http.request.method`,
  `url.path`, `http.response.status_code`, `status` and `duration_ms`. A 5xx is a Warn
  line; the span and the line agree on `status`.

The names are the HTTP family's — the same ones gin, echo and hertz use — so an application
that moves between the stdlib server and gin keeps the same dashboards. The span and the
metrics ride the OTel globals `starter-otel` installs; without it they are no-ops and only
the access log is emitted.

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic/`](examples/basic/) | one server, one `Server` bean, and the middleware kit on its routes: a bearer-authenticated route, an authority-gated route and a CSRF-guarded browser route, all self-asserted at startup |

## Lifecycle

A misconfigured TLS block or an error from the `Server` fails at construction. `Run` binds
the listener immediately — a port conflict fails at startup — and serves after the readiness
signal. `Stop` drains in-flight requests through `http.Server.Shutdown`, so the listener is
released when the server stops.

## Limits worth knowing

- **The mux is empty.** `http.NewServeMux()` registers no route and installs no middleware;
  everything the server serves is the application's `Server` bean's.
- **Two server starters in one process must not share a port.** The application assigns
  non-conflicting addresses.
- **`ca-file` means mTLS.** Setting it requires and verifies client certificates; leave it empty
  for plain TLS.
- **Timeouts are server-wide.** They are properties of the listener the standard assembly owns;
  a server that replaces the assembly owns them.
