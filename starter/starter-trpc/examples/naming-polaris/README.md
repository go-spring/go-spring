# starter-trpc Naming Example (Polaris)

Polaris as a naming service offers two things Consul does not in these examples: load balancing by
weight, and a circuit breaker on a failing instance. The example runs on a fork of the Polaris Go
SDK; "The SDK fork" below says why.

[English](README.md) | [中文](README_CN.md)

## What it is set up to show

Two Greeter instances register into Polaris, `a` with weight 1 and `b` with weight 9. The consumer
calls the service by name through a `polarismesh://` target and runs one of three scenarios,
picked by `SCENARIO`:

| Scenario | What happens | What is asserted |
| --- | --- | --- |
| `weights` | 100 calls | about 10 to `a` and 90 to `b` (weighted random) |
| `failover` | `b` is killed with `docker-compose kill` (SIGKILL — no time to deregister); calls continue | failures at first, then twenty in a row succeed once the breaker has opened for `b` |
| `recover` | `b` is started again; calls continue | both instances answer again after the half-open probe succeeds |

The breaker is tuned in `consumer/trpc_go.yaml` to act within seconds — a one-second check, open
after three consecutive errors, half-open after two — rather than its half-minute defaults.

## What it teaches

**1. Registration and discovery are two plugins.** The server configures `plugins.registry.polarismesh`
— heartbeat, address, services with weights — and names it on its service entry with
`registry: polarismesh`. The caller configures `plugins.selector.polarismesh` and targets
`polarismesh://<service>`.

**2. Weighted random is the default balancer** (`polaris_wr`); an instance's weight is declared at
registration. Consistent hash, ring hash and Maglev are available through `client.WithBalancerName`.

**3. Circuit breaking happens in the caller, with no server-side rule.** The selector reports each
call's result to the breaker, which opens an instance after enough consecutive failures.
`report_any_err_to_selector: true` makes a read error on a reused connection count as a failure,
as the upstream example also does.

**4. A lookup waits for as long as `timeout` says, in milliseconds.** The default is one second,
after which the SDK retries once. The first lookup after a process starts — connect, then fetch
the instances and the rules — often needs longer, so the caller sets `timeout: 3000`, which also
stops the retry that would double the wait. `message_timeout` is a different thing: how long the
SDK waits for a single message on its connection.

**5. The Polaris SDK writes its logs and cache under the working directory**; the keys are `log_dir`
and `persistDir`. On a read-only mount that fails, and a nil-pointer panic in the plugin's
cleanup hides the real error behind an unreadable one.

**6. Polaris's OpenAPI wants a token from a login first**; the server image ships the
`polaris` / `polaris` user.

## The SDK fork

The released polaris-go v1.8.0 asks the server for two things no released server knows: the lane
rules and the nearby-route rule. It asks on every lookup, without a switch to turn it off, and it
waits for everything it asked for before returning an instance list. The newest server release,
v1.18.1, answers neither, so with the released SDK every lookup times out — registering still
works, and the SDK's own quickstart fails the same way against that server.

`go.mod` therefore replaces `github.com/polarismesh/polaris-go` with `github.com/lvan100/polaris-go`,
which is v1.8.0 with two changes:

- a lookup no longer asks for the lane rules or the nearby-route rule. Lane routing and
  nearby routing are consequently off in this example.
- weighted random picks by weight. The original search was off by one: the first instance got
  one extra share, and an instance of weight 1 placed last was never chosen at all, which showed
  up here as 20:80 or 0:100 instead of 10:90.

The fork is the dependency this example stays on; the `replace` does not wait for an upstream
release.

## Smoke Test

```bash
./check.sh
```

The script cross-compiles Linux binaries and runs the three scenarios in order. It starts
`polarismesh/polaris-server:v1.19.0-alpha.0-main`, the version used by the Polaris smoke
checks, which keeps its data in an embedded database, so no MySQL or Redis is needed. Needs
docker; skipped gracefully without it.
