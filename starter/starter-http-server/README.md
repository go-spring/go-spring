# starter-http-server
[English](README.md) | [中文](README_CN.md)

A net/http server as a Go-Spring starter bean — one `gs.Server` per
`${spring.http.<name>}` entry, built by the application's `Driver` bean — plus
the `net/http` security middleware family for it (authentication,
authorization, CORS and CSRF, on top of the shared identity model in
[`cloud/security`](../../cloud/security)). This is the stdlib member of the
server-starter family: same `Driver` seam, same `${driver}` selection, same
lifecycle as `starter-gin` or `starter-echo`; there is no built-in default
HTTP server in `spring/gs` any more, so a process that configures no entry
opens no port.

| Key | Default | Description |
| --- | --- | --- |
| `spring.http.default-driver` | — | `Driver` bean every entry with no `driver` key of its own uses |
| `spring.http.<name>.addr` | — (required) | listen address; the server does not exist without it |
| `spring.http.<name>.driver` | `spring.http.default-driver` | `Driver` bean that assembles the server; empty means the single one in the container — an ambiguity error once several exist |
| `spring.http.<name>.read-timeout` / `write-timeout` / `idle-timeout` | `5s` / `5s` / `60s` | HTTP timeouts (read also bounds header reads) |
| `spring.http.<name>.tls.*` | | server-side TLS; `ca-file` requires client certificates (mTLS) |

| Middleware | What it does |
| --- | --- |
| `Chain(ms...)` | Composes middlewares, outermost-first |
| `Authenticate(v, required)` | Verifies the bearer token via `security.TokenValidator`, attaches the `Authentication` to the request context |
| `Authorize(authorities...)` | Gates a route on authorities (401 anonymous / 403 lacking) |
| `CORS(cfg)` | Adds `Access-Control-Allow-*` headers, answers preflights |
| `CSRF(cfg)` | Double-submit-cookie CSRF defence for browser flows |
| `ServerPolicy(label, mgr) (Middleware, error)` | Inbound admission — and the request's span, metrics and access log, see Observability |

## Quick Start

```go
import (
    "context"
    "net/http"

    "go-spring.org/cloud/security"
    "go-spring.org/spring/gs"
    StarterHTTPServer "go-spring.org/starter-http-server"
)

type apiDriver struct{ v security.TokenValidator }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterHTTPServer.Config) (*StarterHTTPServer.Server, error) {
    s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, c)
    if err != nil {
        return nil, err
    }
    mux := s.ServeMux()
    mux.Handle("/api/me", StarterHTTPServer.Chain(
        StarterHTTPServer.Authenticate(d.v, true),
        StarterHTTPServer.Authorize("orders:read"),
    )(http.HandlerFunc(meHandler)))
    return s, nil
}

func init() {
    gs.Provide(func(v security.TokenValidator) StarterHTTPServer.Driver { return &apiDriver{v} }).Name("api")
}
```

```properties
spring.http.api.addr=127.0.0.1:9090
spring.http.api.driver=api
```
For method-level checks inside a service, use `security.Require` from the
core package. `starter-gin` and `starter-echo` ship no middleware; wrap the
shared `security` primitives in the framework's own handler type where you
need them (see `starter-luohua/example/security_gin.go` for a worked gin
adapter). A runnable, self-verifying example lives in
[example](example/main.go).

## Observability

A request's signals come from `ServerPolicy` — the same division every other starter uses
now: the middleware **declares** what the request is, and the resilience emitter produces the
signals from that declaration. There is nothing else to install:

```go
admit, err := StarterHTTPServer.ServerPolicy("http-server::9090", mgr)
if err != nil {
    return err
}
mux.Handle("/api/me", StarterHTTPServer.Chain(
    admit,
    StarterHTTPServer.CORS(cfg),
    StarterHTTPServer.Authenticate(v, true),
)(handler))
```

(An earlier version had a separate opt-in `Observe()` middleware that built the span and the
instruments itself. It is gone: two middlewares each holding an executor meant two ways to
be observed and one way to be admitted, and the emitter already owns the signals.)

One request produces:

* a server span named `<METHOD> <path>`, carrying `http.request.method`, `url.path` and, on
  exit, `http.response.status_code` plus `status`;
* `http.server.request.duration` (Float64Histogram, seconds) and
  `http.server.active_requests` (Int64UpDownCounter), labelled `http.request.method`,
  `http.response.status_code` and `status`;
* one access-log line, tag `_app_http_server_access`
  (`log.RegisterAppTag("http_server", "access")`), carrying `http.request.method`,
  `url.path`, `http.response.status_code`, `status` and `duration_ms`. A 5xx is a Warn
  line; the span and the line agree on `status`.

The names are the HTTP family's — the same ones gin, echo and hertz use — so an application
that switches between the stdlib server and gin keeps the same dashboards. The span and the
metrics ride the OTel globals `starter-otel` installs; without it they are no-ops and only
the access log is emitted.
