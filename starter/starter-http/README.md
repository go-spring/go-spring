# starter-http

[English](README.md) | [中文](README_CN.md)

Runs Go `net/http` inside a Go-Spring application in two directions from one
module: a server starter and a declarative client starter. Each sub-package is
its own starter with its own key family, component and bean seam; an
application imports only the direction(s) it uses.

| Sub-package | Key family | What it provides |
| --- | --- | --- |
| [`server`](server/README.md) | `spring.http.<name>` | one `gs.Server` bean per entry, assembled by the `Server` bean named after the entry, plus the `net/http` security middleware kit (`Authenticate` / `Authorize` / `CORS` / `CSRF`) |
| [`client`](client/README.md) | `spring.http-client.<name>` | declarative HTTP client: one transport per entry behind `httpclt.DoRequest`, with discovery + load balancing + resilience + trace propagation |

```bash
go get go-spring.org/starter-http
```

```go
import _ "go-spring.org/starter-http/server" // http-server component
import _ "go-spring.org/starter-http/client" // http-client component
```
