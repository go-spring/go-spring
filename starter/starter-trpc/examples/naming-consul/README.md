# starter-trpc Service Discovery Example (Consul)

Two instances of one service register into Consul; the caller reaches the service by name, and the
registry decides which instance answers. Stop one instance and the caller reaches only the other.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. How a provider registers.** Naming is a plugin, configured in two places of
`provider/trpc_go.yaml`:

```yaml
plugins:
  naming:
    consul:
      address: ${CONSUL_ADDR}
      services:
        - trpc.helloworld.naming.Greeter   # what this process provides
server:
  service:
    - name: trpc.helloworld.naming.Greeter
      ip: ${PROVIDER_IP}
      port: ${PROVIDER_PORT}
```

The plugin registers a registry under each name in `services`, and the framework finds it **by the
service entry's name** — the two must match. Registration happens once the listener is up and
deregistration when the process stops gracefully; the code only imports the plugin.

**2. How a caller discovers.** The target names a selector, not an address:

```yaml
client:
  service:
    - callee: trpc.helloworld.naming.Greeter
      target: consul://trpc.helloworld.naming.Greeter
      loadbalance: round_robin
```

The scheme of `target` is the selector's name. Built-in balancers: `round_robin`,
`weight_round_robin`, `consistent_hash`, `random`.

**3. `${...}` is the framework's own placeholder**, expanded from the environment when the file is
loaded, so one file serves any number of instances. Upstream warns against a `$` anywhere else.

**4. The registered address must be reachable by Consul**, which health-checks every instance over
TCP and drops it from discovery when the check goes critical. That is why the providers, the
consumer and Consul share one docker network here. Registering `127.0.0.1` with a containerized
Consul is the classic mistake: Consul would be probing itself.

**5. One file is one global config**: a process has one server, so several instances are several
processes.

**6. A process that only calls** still needs the framework file loaded, or no plugin and no client
backend is registered. The starter's `SetupFunc` is for that: it runs once the file is loaded. The
consumer's self-test waits for that signal before calling — it starts concurrently with the wiring.

## Layout

- `provider/`: one service instance, told apart by `PROVIDER_INSTANCE`, `PROVIDER_IP`, `PROVIDER_PORT`
- `consumer/`: calls by name, asserts which instances answered
- `docker-compose.yml`: Consul, the two providers and the consumer on one network
- `check.sh`: drives the whole flow

## Smoke Test

```bash
./check.sh
```

The script cross-compiles Linux binaries and checks, in order: both instances register healthy →
the consumer reaches both → one is stopped (a graceful stop deregisters it) → the consumer reaches
only the other. Needs docker; skipped gracefully without it. Exit code 0 means pass.
