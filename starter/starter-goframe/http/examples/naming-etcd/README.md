# starter-goframe/http Naming (etcd)

[English](README.md) | [中文](README_CN.md)

One HTTP entry registers its service name into etcd, and a gclient resolves
that name to the instance without knowing its address.

## What it teaches

**1. The registry is set before construction.** `ghttp.Server` snapshots
`gsvc.GetRegistry()` when it is built, so the example installs the etcd
registry in `init`.

**2. `name` is the service name — and one HTTP service per process.** The
entry's `spring.goframe-http.<name>.name` is what it registers and what the
client asks for. It is also the ghttp server name, which goframe keeps in one
process-wide registry: two HTTP entries sharing a name are the same server
(goframe's duplicate-route check fails at Run). Scaling an HTTP service means
more processes registering the same name, not more entries.

**3. ghttp does not register a loopback address.** It registers what it
listens on and aborts with "no endpoints found" for `127.0.0.1`; `0.0.0.0`
makes it register the host's intranet IP, which the discovery client dials.

**4. The client's URL host is a service name.** `g.Client().Discovery(registry)`
turns `http://<service-name>/hello` into a registry lookup: the URL's host is
never a network host.

**5. Shutdown deregisters.** The example asserts the key is gone and the
listener is closed after the container stops.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-http.default-driver=app

spring.goframe-http.api.addr=0.0.0.0:18201
spring.goframe-http.api.name=goframe-http-naming
```

`ETCD_ADDR` overrides the default `127.0.0.1:2379`.

## Manual testing

Start etcd first:

```bash
docker compose up -d etcd
go run . -manual
```

In another terminal, watch the registry:

```bash
etcdctl --endpoints=127.0.0.1:2379 get /service --prefix --keys-only
```

Press `Ctrl+C`, then stop etcd with `docker compose down -v`.

## Smoke test

```bash
./check.sh
```

The script starts etcd with docker compose (and skips gracefully when docker is
missing), runs the example's real registration/resolution assertions, requires
`SMOKE OK`, and checks the port is released on SIGTERM.
