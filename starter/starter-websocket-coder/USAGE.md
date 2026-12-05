# starter-websocket-coder Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). Protocol semantics are
[coder/websocket's](https://github.com/coder/websocket); the capability contract is
`go-spring.org/cloud/websocket`.

**Activation**: any `spring.websocket.*` property — the module is
`gs.Module(gs.OnProperty("spring.websocket"))`. Each `spring.websocket.<name>` entry whose
`backend` is `coder` becomes one instance; `conf.BindByBackend` claims only those entries.
**No-port design**: the starter contributes the capability `websocket.Upgrader` plus the raw
`*coder.websocket.AcceptOptions`; both are beans named after the instance.

---

## 1. Complete worked project

**router.go**:

```go
package router

import (
    "context"
    "net/http"

    capws "go-spring.org/cloud/websocket"
    "go-spring.org/log"
    "go-spring.org/spring/gs"
)

type Controller struct{}

func (c *Controller) Echo(ctx context.Context, conn capws.Conn) {
    defer conn.Close()
    for {
        mt, msg, err := conn.Read(ctx)
        if err != nil {
            return
        }
        if err = conn.Write(ctx, mt, msg); err != nil {
            return
        }
    }
}

func init() {
    gs.Provide(&Controller{})

    // Inject the capability, not coder.
    gs.Provide(func(c *Controller, upgrader capws.Upgrader) *gs.HttpServeMux {
        mux := http.NewServeMux()
        mux.Handle("/echo", requireApp(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            conn, err := upgrader.Upgrade(w, r)
            if err != nil {
                log.Error(r.Context(), log.TagAppDef, err, "Failed to upgrade /echo")
                return
            }
            c.Echo(r.Context(), conn)
        })))
        return &gs.HttpServeMux{Handler: mux}
    })
}
```

**conf/app.properties**:

```properties
spring.http.server.addr=:9797
spring.http.server.read-timeout=0
spring.http.server.write-timeout=0
spring.http.server.idle-timeout=0

spring.websocket.ws.backend=coder
spring.websocket.ws.subprotocols=echo.v1
spring.websocket.ws.insecure-skip-verify=false
spring.websocket.ws.origin-patterns=chat.example.com
spring.websocket.ws.compression-mode=1
spring.websocket.ws.compression-threshold=0
```

---

## 2. Assembly & timing

```
import starter-websocket-coder
  └─ gs.Module(gs.OnProperty("spring.websocket"))
        └─ conf.BindByBackend[Config](p, "${spring.websocket}", "coder")
              └─ per claimed <name>:
                   Provide(NewAcceptOptions).Name(<name>)          // raw *coder.websocket.AcceptOptions
                   Provide(adapter).Name(<name>)                  // cloud/websocket.Upgrader

gs.Run()
  ├─ config bind: ${spring.websocket.<name>} → Config (backend required)
  ├─ bean wiring: your *gs.HttpServeMux provider gets the capability injected
  └─ run: nothing else — no server, no port, no lifecycle.
```

### 2.2 One connection, layer by layer

1. gs HTTP server dispatches to your mux.
2. The guard middleware runs before the upgrade.
3. `upgrader.Upgrade(w, r)` calls coder's `websocket.Accept(w, r, *AcceptOptions)`.
4. `capws.Conn.Read/Write` pass ctx straight to coder, so cancellation and deadlines are
   honoured natively. `Close()` closes the connection immediately.

---

## 3. Per-key behavior reference

All keys live under `spring.websocket.<name>.`; the entry name is the bean name. Keys are
exact-match camelCase.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required**; must be `coder`. | Missing/wrong → not claimed; missing backend is a bind error. |
| `subprotocols` | []string | — | coder selects the first server-listed protocol the client also requests. | Mismatch ⇒ no subprotocol. |
| `insecure-skip-verify` | bool | `false` | Skips coder's Origin verification. | Testing only; unsafe in production. |
| `origin-patterns` | []string | — | Allowed Origin patterns. | Unlisted origins get 403. |
| `compression-mode` | int | `0` | coder's compression mode. | Higher modes trade CPU for size. |
| `compression-threshold` | int | `0` | Minimum payload size to compress. | 0 compresses everything. |

For options the capability does not model, inject the raw `*coder.websocket.AcceptOptions` bean
(same instance name) and call `websocket.Accept` yourself.

---

## 4. Verification & fault drills

```bash
go run . &
cd example && ./check.sh      # self-asserting smoke
```

The example asserts: text echo, JSON echo, the auth gate, Origin verification, subprotocol
negotiation, and the capability adapter round-trip.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Connections drop after ~5s/60s | HTTP server timeouts | zero `spring.http.server.*Timeout`. |
| Browser gets 403 | Origin matches no pointer in `origin-patterns` | Add the pattern or disable verification for a test. |
| Subprotocol empty | client/server lists don't intersect | Align the lists. |
| Entry not claimed | `backend` missing or not `coder` | Set `backend=coder`. |
| Need options not modeled | e.g. custom compression tuning | inject the raw `*coder.websocket.AcceptOptions` bean. |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 6 (incl. `backend`) |
| Required | 1 (`backend`) |
| Quickstart external deps | 0 |
| "Watch out" entries | 2 (server timeouts; Origin verification) |

Design notes:

1. The sibling `starter-websocket-gorilla` uses the SAME `spring.websocket` namespace with
   `backend=gorilla`; an entry belongs to exactly one backend.
2. `insecure-skip-verify` is a deliberate escape hatch for tests; it must not be the production
   default.
3. No observability yet.
