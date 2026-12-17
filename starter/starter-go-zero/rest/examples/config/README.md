# starter-go-zero/rest Configuration Example

[English](README.md) | [中文](README_CN.md)

Shows the starter's one configuration path and its one native code hook:

- `conf/api.yaml` is go-zero's own `RestConf`, loaded by `conf.Load`. Timeouts,
  `MaxBytes`, middleware switches and the rest of the native fields are
  configured with go-zero's keys — there is no parallel Go-Spring mirror.
- `Driver` is not a second config path. It returns `rest.RunOption` values
  for what go-zero expresses in code, here a custom 404 handler.

## What it teaches

**1. Native RestConf fields are configuration.** `MaxBytes: 64` is enforced by
go-zero's MaxBytes middleware before the handler runs; the example posts 100
bytes and expects `413`.

**2. RunOptions are code.** A custom 404 has no config-file form, so it comes
from the `Driver` bean:

```go
gs.Provide(func() StarterGoZeroREST.Driver { return apiDriver{} }).Name("api")

// options is the native option list the server is built with.
func (apiDriver) options(c StarterGoZeroREST.Config) ([]rest.RunOption, error) {
	return []rest.RunOption{rest.WithNotFoundHandler(myNotFound)}, nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	opts, _ := apiDriver{}.options(c)
	srv, err := StarterGoZeroREST.NewServer(c, nil, opts...) // the file's settings, then these
	if err != nil {
		return nil, err
	}
	routes(srv.REST())
	return srv, nil
}
```

**3. The endpoint stays in Go-Spring.** `addr` replaces the file's Host/Port;
everything else is native.

## Routes

| Route | Result |
| --- | --- |
| `GET /ok` | `200 {"message":"ok"}` |
| `GET /missing` | `404 custom not found`, from `Driver` |
| `POST /echo` with 100 bytes | `413`, from native `MaxBytes` |
| `POST /echo` with `hello` | `200 {"bytes":5}` |

## Smoke test

```bash
./check.sh
```

The example self-asserts every row above and prints `SMOKE OK`; no external
service is needed.
