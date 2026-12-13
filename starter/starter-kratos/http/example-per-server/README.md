# starter-kratos/http per-server example

[English](README.md) | [中文](README_CN.md)

This example shows the **per-server** registration shape for the kratos HTTP starter: two
configured instances (`api` on `127.0.0.1:18061`, `admin` on `127.0.0.1:18062`), each
selecting its own named `RegisterFunc` bean through the entry's `register-func` key.
Selection is explicit configuration, not convention — with two named beans and no
`register-func` key, wiring is ambiguous and fails loud, so neither instance can pick up the
other's routes.

## RegisterFunc beans

Two `RegisterFunc` beans, each owning one instance's routes:

```go
gs.Provide(func() StarterKratosHTTP.RegisterFunc {
	return func(_ string, s *StarterKratosHTTP.Server) error {
		s.HTTP().HandleFunc("/whoami", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("api"))
		})
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterKratosHTTP.RegisterFunc {
	return func(_ string, s *StarterKratosHTTP.Server) error {
		s.HTTP().HandleFunc("/whoami", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("admin"))
		})
		return nil
	}
}).Name("adminRegister").Caller(1)
```

Each bean answers `/whoami` with its instance tag, which is how the self-test proves the
right bean was selected.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos servers own their ports.
spring.http.server.enabled=false

# Two instances with distinct kratos names, each selecting its own RegisterFunc
# bean by name.
spring.kratos-http.api.addr=127.0.0.1:18061
spring.kratos-http.api.name=kratos-http-ps-api
spring.kratos-http.api.register-func=apiRegister

spring.kratos-http.admin.addr=127.0.0.1:18062
spring.kratos-http.admin.name=kratos-http-ps-admin
spring.kratos-http.admin.register-func=adminRegister
```

## Running

```bash
./check.sh
```

`check.sh` builds and runs the example; the self-test requests
`http://127.0.0.1:18061/whoami` and `http://127.0.0.1:18062/whoami`, and exits non-zero
unless they answer `api` and `admin` respectively. Exit code 0 means pass.

Manual verification:

```bash
go run . -manual
# curl http://127.0.0.1:18061/whoami ; curl http://127.0.0.1:18062/whoami
```

## Contrast with the dispatch example

The sibling dispatch shape uses ONE `RegisterFunc` bean that switches on the `name` it is
handed, so neither entry needs a `register-func` key. This example instead keeps one bean per
instance and selects it explicitly.
