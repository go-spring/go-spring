# starter-session-redis

[English](README.md) | [中文](README_CN.md)

`starter-session-redis` contributes Redis-backed
[`session.SessionStore`](../../../cloud/experimental/session) bean to a Go-Spring application,
so replicas share HTTP sessions: replica A writes, replica B reads —
the Spring Session equivalent, expressed with a middleware plus config instead of
`@EnableRedisHttpSession`.

It follows the *Contributor* archetype (see
[starter/DESIGN.md](../../DESIGN.md)): the starter exports no port and holds no
client of its own. It reuses the `*gredis.Client` bean registered by
`starter-redigo` and contributes a bean behind the framework-neutral
`session.SessionStore` seam. Switching the session backend to any other
implementation with a `backend` value, exactly like `spring.lock` / `spring.gorm`;
switching to another backend (e.g.
[`starter-session-memory`](../starter-session-memory/)) is therefore a
blank-import swap — no business code changes.

## Installation

```bash
go get go-spring.org/starter-session-redis
```

## Quick Start

### 1. Import both starters

```go
import (
    _ "go-spring.org/starter-redigo"
    _ "go-spring.org/starter-session-redis"
)
```

### 2. Configure a Redis client, then a session store that references it

```properties
# A Redis client managed by starter-redigo.
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379

# A session store bound to that client. `backend` selects the implementation;
# `client` is the redis instance name.
spring.session.web.backend=redis
spring.session.web.client=cache
spring.session.web.key-prefix=myapp:session:
```

`backend` and `client` are **required**. Booting without `backend` fails with
`backend is required`; booting without `client` fails fast — the starter
refuses to silently default to some arbitrary Redis instance.

### 3. Inject the store and mount the session middleware

The store exports behind the `session.SessionStore` interface, under its bare
instance name `web` (the backend never appears in bean wiring). Hand it to a
`session.Manager` and wrap your handler; the middleware reads the session id from
the request cookie, loads the session into the context, and writes it back before
the response headers are sent.

```go
import (
    "net/http"

    "go-spring.org/spring/gs"
    "go-spring.org/cloud/experimental/session"
)

gs.Provide(func(store session.SessionStore) *gs.HttpServeMux {
    mgr := session.NewManager(store, session.Options{
        CookieName:  "SESSION",
        IdleTimeout: 30 * time.Minute, // sliding: refreshed on every request
        Secure:      true,             // send only over HTTPS in production
    })

    mux := http.NewServeMux()
    mux.HandleFunc("/cart/add", func(w http.ResponseWriter, r *http.Request) {
        s, _ := session.FromContext(r.Context())
        s.Set("item", r.URL.Query().Get("item"))
    })
    mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
        s, _ := session.FromContext(r.Context())
        s.RenewID()               // rotate the id after auth — defeats fixation
        s.Set("user", "alice")
    })

    return &gs.HttpServeMux{Handler: mgr.Middleware(mux)}
}, gs.TagArg("web"))
```

Because the middleware talks only to `session.SessionStore`, several `Manager`s
across several replicas backed by the same Redis share session state
transparently.

## Configuration

All keys sit under `spring.session.<name>` with `backend=redis`:

| Key          | Default     | Description                                                                        |
|--------------|-------------|------------------------------------------------------------------------------------|
| `backend`    | —           | **Required.** Implementation selector; only `redis` is valid here.           |
| `client`     | —           | **Required.** Name of the `*gredis.Client` bean under `spring.redis.<client>`.   |
| `key-prefix` | `session:`  | Prepended to every session id so multiple apps can share a Redis instance safely.  |

Cookie name, path, `Secure`, `SameSite`, and the idle timeout are set on
`session.Options` when you build the `Manager` — they are HTTP concerns, not
storage concerns, so they live with the middleware rather than in the store
config.

## Behavior

* **Cross-replica sharing** — the session lives in Redis under its id; any
  replica that receives the cookie loads the same session.
* **Sliding renewal** — every request that carries a session refreshes the Redis
  key TTL (and the cookie `Max-Age`) to the idle timeout, so an active session
  stays alive; an idle one expires exactly `IdleTimeout` after the last request.
* **Session-fixation defense** — `Session.RenewID()` rotates the id (deleting the
  old Redis entry) while preserving attributes; call it right after login.
* **Lazy allocation** — a visitor who never writes to the session gets no cookie
  and creates no Redis entry; the first `Set` issues the id.
* **Secure ids** — 256 bits of `crypto/rand`, so ids are unguessable.
* **Fail-fast configuration** — a missing `backend` or `client` refuses to boot
  instead of surfacing on the first session read.

## Design Notes

* **This starter is storage only.** Cookie parsing, lazy allocation, write-back and
  the `Manager` middleware live in `cloud/experimental/session`; this starter maps one
  config entry to a `SessionStore` and nothing more.
* **The bean is named by the instance alone.** Every session backend contributes
  to the same `session.SessionStore` seam from the shared `spring.session` table,
  so one name is one entry and two backends can never register the same
  (name, `SessionStore`) pair.
* **One instance per named Redis client.** A `SessionStore` reuses the
  `*gredis.Client` bean named by `client=`; the client's lifecycle belongs to
  `starter-redigo`, so there is no destroy hook here.
* **Sessions are stored as JSON.** The store implements the narrow `ByteStore` seam
  and is lifted by `FromByteStore`, which JSON-encodes
  `sessionData{Attributes, CreatedAt}` — so session attributes must be
  JSON-serializable.
* **Lifetime is the Redis key TTL.** Each save writes a key TTL; Redis enforces
  expiry and sliding renewal, and `redis.Nil` maps to a miss — no separate reaper
  runs.
* **The session cookie is always HttpOnly.** `Manager` offers no toggle: a
  JS-readable session cookie is essentially always a bug, and a `bool` zero value
  could not distinguish an explicit `false`.

## Testing

* `go test ./...` covers wiring and contract only: config binding, bean
  registration, and the `Store`'s `session.SessionStore` lift. It uses
  substitutes and needs no Redis.
* Real Redis behavior — cross-replica sharing, prefixed key layout and TTL,
  id rotation, idle expiry — is proven by the self-asserting
  [`examples/basic/wiring_test.go/`](examples/basic/wiring_test.go). Run `examples/basic/wiring_test.go/check.sh` (docker compose) or
  `cd examples/basic/wiring_test.go && go run .` against a local Redis; a non-zero exit means failure.
