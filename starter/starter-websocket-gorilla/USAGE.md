# starter-websocket-gorilla Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). Protocol semantics are
[gorilla/websocket's](https://github.com/gorilla/websocket); the capability contract is
`go-spring.org/cloud/websocket`.

**Activation**: any `spring.websocket.*` property — the module is
`gs.Module(gs.OnProperty("spring.websocket"))`. Each `spring.websocket.<name>` entry whose
`backend` is `gorilla` becomes one instance; `conf.BindByBackend` claims only those entries.
**No-port design**: the starter contributes the capability `websocket.Upgrader` plus the raw
`*gorilla.Upgrader`; both are beans named after the instance.

---

## 1. Complete worked project

An echo service with subprotocol negotiation, origin allowlisting, compression, and an auth
gate in front of the upgrade.

**router.go** — the application's entire WebSocket surface:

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

    // Inject the capability, not gorilla.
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
# --- the HTTP server owns the port (starter-websocket-gorilla owns none) -------------
spring.http.server.addr=:9696
# Long-lived connections: zero the server timeouts or they cut sockets mid-stream.
spring.http.server.read-timeout=0
spring.http.server.write-timeout=0
spring.http.server.idle-timeout=0

# --- one upgrader instance (keys are exact-match camelCase) -------------------
spring.websocket.ws.backend=gorilla
spring.websocket.ws.handshake-timeout=10s
spring.websocket.ws.read-buffer-size=1024
spring.websocket.ws.write-buffer-size=1024
spring.websocket.ws.enable-compression=true
spring.websocket.ws.allowed-origins=http://127.0.0.1:9696
spring.websocket.ws.subprotocols=echo.v1
```

---

## 2. Assembly & timing

```
import starter-websocket-gorilla
  └─ gs.Module(gs.OnProperty("spring.websocket"))
        └─ conf.BindByBackend[Config](p, "${spring.websocket}", "gorilla")
              └─ per claimed <name>:
                   Provide(NewUpgrader).Name(<name>)            // raw *gorilla.Upgrader
                   Provide(adapter).Name(<name>)                // cloud/websocket.Upgrader

gs.Run()
  ├─ config bind: ${spring.websocket.<name>} → Config (backend is required)
  ├─ bean wiring: your *gs.HttpServeMux provider gets the capability injected
  └─ run: nothing else — no server, no port, no lifecycle, no shutdown hooks.
     Connection lifecycle is gorilla/websocket's.
```

### 2.2 One connection, layer by layer

`GET /echo` with `Sec-WebSocket-Protocol: echo.v1`:

1. The gs HTTP server dispatches to your mux.
2. Your guard middleware runs *before* the upgrade.
3. `upgrader.Upgrade(w, r)` — origin check, subprotocol negotiation and handshake
   timeout behave as configured for the `gorilla` backend.
4. The handler reads/writes through `capws.Conn`: `Read(ctx)` returns `(MessageType, []byte, error)`,
   `Write(ctx, typ, payload)` sends one message. A context deadline becomes the underlying
   read/write deadline; cancellation without a deadline is observed by the next operation.

---

## 3. Per-key behavior reference

All keys live under `spring.websocket.<name>.` — the entry name is the bean name. Keys are
**exact-match camelCase** (no relaxed binding).

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required**; must be `gorilla`. Selects the implementation. | Missing/wrong → not claimed by this starter; a missing backend is a bind error. |
| `handshake-timeout` | duration | `10s` | Bounds the server-side handshake read. | Too low kills slow/mobile clients mid-handshake. |
| `read-buffer-size` | int | `1024` | I/O buffer for the connection's reader. | Too small ⇒ fragmented reads; too big ⇒ memory per connection. |
| `write-buffer-size` | int | `1024` | I/O buffer for the writer. | Same tradeoff on the write path. |
| `enable-compression` | bool | `false` | permessage-deflate (RFC 7692); the client must negotiate it too. | Enabled without client support ⇒ plain frames. |
| `subprotocols` | []string | — | Advertised in preference order; first client match wins. | Mismatch ⇒ no subprotocol on the conn (silent). |
| `allowed-origins` | []string | — | Empty keeps gorilla's same-origin policy; else an exact-match allowlist; `*` accepts any. | Unlisted origins get 403 at upgrade. |

For behavior the capability does not model (custom `CheckOrigin` function, `Error` hook), inject
the raw `*gorilla.Upgrader` bean (same instance name) and upgrade through it directly.

---

## 4. Verification & fault drills

```bash
go run . &
curl -si -H 'X-App: go-spring' 'localhost:9696/echo'    # 400/426 without upgrade headers
cd example && ./check.sh                                # self-asserting smoke
```

The example asserts: text echo, JSON echo, the auth gate, subprotocol negotiation, and the
capability adapter round-trip.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Connections drop after ~5s/60s | built-in HTTP server timeouts cut streams | zero `spring.http.server.*Timeout`. |
| Browser gets 403 at connect | Origin not in `allowed-origins` | Add the exact Origin; `*` only for public endpoints. |
| Subprotocol empty | client's protocols don't intersect `subprotocols` | Align the lists. |
| Key seems ignored | camelCase exact-match keys | Use the literal tag spelling. |
| Need a custom CheckOrigin | no config key | inject the raw `*gorilla.Upgrader` bean. |
| Entry not claimed | `backend` missing or not `gorilla` | Set `backend=gorilla`. |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 7 (incl. `backend`) |
| Required | 1 (`backend`, `url`-style); all tuning keys optional |
| Quickstart external deps | 0 |
| "Watch out" entries | 2 (server timeouts; CheckOrigin ceiling) |

Design notes:

1. camelCase keys deviate from the repo's kebab-case convention — exact-match binding makes
   kebab variants silently inert.
2. The sibling `starter-websocket-coder` uses the SAME `spring.websocket` namespace with
   `backend=coder`; an entry belongs to exactly one backend.
3. No observability yet: an upgrade-failure counter would be the natural next signal.
