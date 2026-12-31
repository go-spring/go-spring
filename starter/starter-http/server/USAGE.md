# starter-http/server Usage

[English](USAGE.md) | [中文](USAGE_CN.md)

Anchored on the self-verifying [examples/basic/](examples/basic/main.go) (`./check.sh`
exits 0).

## 1. Quick start

No external dependencies:

```
go get go-spring.org/starter-http
```

```properties
# conf/app.properties — one net/http server instance, built by the Server bean below
spring.http.api.addr=127.0.0.1:9090
```

```go
gs.Provide(func() StarterHTTPServer.Server { return apiServer{} }).Name("api")
// apiServer.Build: NewInstance, then the routes on s.ServeMux, each wrapped by
// the Chain below.
```

The token comes from an injected `security.TokenValidator` (contributed by
`starter-oauth2-resource-server` or `starter-security-jwt` per configuration),
or from your own implementation.

## 2. Configuration

The server keys are `spring.http.<name>.addr` (required), `read-timeout`,
`write-timeout`, `idle-timeout` and the `tls` block; see the README.

## 3. API

- `Server` / `NewInstance` / `Instance.ServeMux` / `ServerStarter` — the server
  seam, identical in shape to every other server starter. Every entry
  `spring.http.<name>` requires one `Server` bean named `<name>`; its `Build`
  calls `NewInstance` and registers routes on `Instance.ServeMux`, and
  middleware is set through `Instance.HTTPServer.Handler`.
- `Chain(ms ...Middleware) Middleware` — composes middlewares, outermost first;
  the canonical order is `Chain(CORS, CSRF, Authenticate, Authorize)`.
- `Authenticate(v security.TokenValidator, required bool)` — with no token,
  `required=true` yields 401 and `false` passes through; an invalid token always
  yields 401.
- `Authorize(authorities ...string)` — anonymous yields 401; an authenticated
  caller missing any required authority yields 403; with no arguments it only
  requires an authenticated caller.
- `ServerPolicy(label, rt) (Middleware, error)` — inbound admission, and the request's span +
  metrics + access log; see §4.
- `CORS(CORSConfig)` / `CSRF(CSRFConfig)` — see the constraints in
  [cloud/security DESIGN](../../../cloud/security/README.md) (wildcard ×
  credentials, double-submit cookie).

## 4. Operations

The security middlewares emit no logs or metrics; observability comes from the
server side and from governance. The CSRF cookie/header names default
to `csrf_token` / `X-CSRF-Token`, matching the gin and echo shells.

A request's signals come from `ServerPolicy`: the middleware declares what the
request is, and the resilience emitter produces the signals from that
declaration.

```go
admit, err := httpsvr.ServerPolicy("http-server::9090", rt)
if err != nil {
    return err
}
mux.Handle("/api/me", httpsvr.Chain(
    admit,
    httpsvr.CORS(cfg),
    httpsvr.Authenticate(v, true),
)(handler))
```

One request produces:

- a server span named `<METHOD> <route>` — the matched `ServeMux` pattern when the middleware
  runs inside a mux route, else the concrete URL path — with attributes `http.request.method`
  and `url.path`, plus `http.response.status_code` and `status` on the way out;
- two metrics: `http.server.request.duration` (Float64Histogram, seconds) and
  `http.server.active_requests` (Int64UpDownCounter), labelled
  `http.request.method`, `http.response.status_code` and `status`;
- one access-log line, tag `_app_http_server_access`
  (`log.RegisterAppTag("http_server", "access")`), with fields
  `http.request.method`, `url.path`, `http.response.status_code`, `status` and
  `duration_ms`; a 5xx is a Warn line.

The names match the gin/echo/hertz HTTP family, so an application
switching between the stdlib server and gin keeps the same dashboards. The span
and the metrics ride the OTel globals starter-otel installs; without it they are
no-ops and only the access log is written.

## 5. Design checklist

| Measure | Value |
|---------|-------|
| Own configuration keys | `spring.http.<name>.addr`, `read-timeout`, `write-timeout`, `idle-timeout`, `tls.*` |
| External dependencies | 0 |
| Beans | one `gs.Server` per configured entry, built by the application's `Server` bean |
