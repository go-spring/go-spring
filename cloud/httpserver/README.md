# httpserver

[English](README.md) | [中文](README_CN.md)

`httpserver` owns the listen and transport configuration shared by the HTTP
server starters. Embed `TransportConfig` anonymously in a starter's `Config`
and the fields bind at the same level:

```go
type Config struct {
	httpserver.TransportConfig
	Driver string `value:"${driver:=}"`
}
```

| Field | Default | Description |
| --- | --- | --- |
| `Addr` | required | Listen address; binding fails when empty. |
| `ReadTimeout` | `5s` | Read timeout; also bounds header reads in `net/http`. |
| `WriteTimeout` | `5s` | Write timeout. |
| `IdleTimeout` | `60s` | Idle connection timeout. |
| `TLS` | disabled | Server-side TLS; `ca-file` requires and verifies client certificates. |

The tags carry no family prefix, so the entry keeps its existing flat keys such
as `spring.http.<name>.addr`, `spring.http.<name>.read-timeout` and
`spring.http.<name>.tls.*`.
