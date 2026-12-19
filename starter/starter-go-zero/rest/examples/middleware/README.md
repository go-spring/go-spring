# starter-go-zero/rest Middleware Example

[English](README.md) | [中文](README_CN.md)

Shows where middleware lives in the starter's model:

- go-zero's built-in middlewares (recovery, log, timeout, stats, MaxBytes, ...)
  are switched by the native `RestConf` in `conf/api.yaml`. They are
  configuration, not starter code.
- the application's own middleware is installed on the live server with `s.Use`
  inside the `Server` bean, after `Build` has called `NewInstance`.

## What it teaches

**1. `s.Use` appends to go-zero's native chain.** The application's middleware
runs inside the built-in chain, so the starter adds no ordering rules of its own:

```go
s.Use(counting)
s.Use(requestID)
s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/greet", Handler: greet})
s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/panic", Handler: boom})
```

**2. Recovery is go-zero's.** `/panic` panics on purpose. go-zero's built-in
recovery middleware turns it into a 500, the process keeps serving, and the next
`/greet` succeeds. The starter installs nothing.

**3. The self-test proves execution.** A counter behind the middleware and the
`x-request-id` response header show the middleware really ran, not merely that
the route exists.

## Routes

| Route | Result |
| --- | --- |
| `GET /greet?name=world` | `200 {"message":"Hi, world"}`, with `x-request-id` |
| `GET /panic` | `500`, recovered by go-zero's native recovery |
| `GET /greet?name=after` | `200`, proving the server survived the panic |

## Smoke test

```bash
./check.sh
```

The example self-asserts the three rows and prints `SMOKE OK`; no external
service is needed.
