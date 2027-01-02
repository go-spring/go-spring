# starter-go-zero/rest Configuration Example

[English](README.md) | [中文](README_CN.md)

Shows the starter's one configuration path and its one native code hook:

- `conf/api.yaml` is go-zero's own `RestConf`, loaded by `conf.Load`. Timeouts,
  `MaxBytes`, middleware switches and the rest of the native fields are
  configured with go-zero's keys — there is no parallel Go-Spring mirror.
- The `Server` bean is not a second config path. It hands `rest.RunOption`
  values to `NewInstance` for what go-zero expresses in code, here a custom
  404 handler.

## What it teaches

**1. Native RestConf fields are configuration.** `MaxBytes: 64` is enforced by
go-zero's MaxBytes middleware before the handler runs; the example posts 100
bytes and expects `413`.

**2. RunOptions are code.** A custom 404 has no config-file form, so the
`Server` bean hands it to `NewInstance`:

```go
gs.Provide(func() StarterGoZeroREST.Server { return apiServer{} }).Name("go-zero-rest")

func (apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil,
		rest.WithNotFoundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "custom not found")
		})))
	if err != nil {
		return nil, err
	}
	s := instance.REST
	s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/ok", Handler: ok})
	s.AddRoute(rest.Route{Method: http.MethodPost, Path: "/echo", Handler: echo})
	return instance, nil
}
```

**3. The endpoint stays in Go-Spring.** `addr` replaces the file's Host/Port;
everything else is native.

## Routes

| Route | Result |
| --- | --- |
| `GET /ok` | `200 {"message":"ok"}` |
| `GET /missing` | `404 custom not found`, from the `Server` bean |
| `POST /echo` with 100 bytes | `413`, from native `MaxBytes` |
| `POST /echo` with `hello` | `200 {"bytes":5}` |

## Smoke test

```bash
./check.sh
```

The example self-asserts every row above and prints `SMOKE OK`; no external
service is needed.
