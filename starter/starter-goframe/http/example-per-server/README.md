# starter-goframe/http per-server example

[English](README.md) | [中文](README_CN.md)

This example shows the **per-server** registration shape for the goframe HTTP starter: two
configured instances (`api` on `127.0.0.1:18011`, `admin` on `127.0.0.1:18012`), each
selecting its own named `RegisterFunc` bean through the entry's `register-func` key.
Selection is explicit configuration, not convention — with two named beans and no
`register-func` key, wiring is ambiguous and fails loud, so neither instance can pick up the
other's routes.

## RegisterFunc beans

Two `RegisterFunc` beans, each owning one instance's routes:

```go
gs.Provide(func() StarterGoFrameHTTP.RegisterFunc {
	return func(_ string, s *StarterGoFrameHTTP.Server) error {
		s.HTTP().BindHandler("/whoami", func(r *ghttp.Request) { r.Response.Write("api") })
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterGoFrameHTTP.RegisterFunc {
	return func(_ string, s *StarterGoFrameHTTP.Server) error {
		s.HTTP().BindHandler("/whoami", func(r *ghttp.Request) { r.Response.Write("admin") })
		return nil
	}
}).Name("adminRegister").Caller(1)
```

Each bean answers `/whoami` with its instance tag, which is how the self-test proves the
right bean was selected.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the goframe servers own their ports.
spring.http.server.enabled=false

# Two instances, each naming its own RegisterFunc bean. With two named beans
# and no register-func key, wiring would be ambiguous and fail loud.
spring.goframe-http.api.addr=127.0.0.1:18011
spring.goframe-http.api.name=goframe-http-ps-api
spring.goframe-http.api.register-func=apiRegister

spring.goframe-http.admin.addr=127.0.0.1:18012
spring.goframe-http.admin.name=goframe-http-ps-admin
spring.goframe-http.admin.register-func=adminRegister
```

## Running

```bash
./check.sh
```

`check.sh` builds and runs the example; the self-test requests
`http://127.0.0.1:18011/whoami` and `http://127.0.0.1:18012/whoami`, and exits non-zero
unless they answer `api` and `admin` respectively. Exit code 0 means pass.

Manual verification:

```bash
go run . -manual
# curl http://127.0.0.1:18011/whoami ; curl http://127.0.0.1:18012/whoami
```

## Contrast with the dispatch example

The sibling `example-basic` uses ONE `RegisterFunc` bean that dispatches on the `name` it is
handed, so neither entry needs a `register-func` key. This example instead keeps one bean per
instance and selects it explicitly.
