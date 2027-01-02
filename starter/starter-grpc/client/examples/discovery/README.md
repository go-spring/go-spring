# starter-grpc/client discovery example

Shows the client-side load-balancing adapter over service discovery. The example
starts three in-process Echo backends, publishes them through a dynamic
discovery backend and drives the gRPC client registered by the
`spring.grpc-client.echo` entry:

- **Even distribution** — round-robin spreads requests evenly across the three
  instances.
- **Breaker eviction + recovery** — a backend that starts returning errors is
  suspended within a few requests, then readmitted after it recovers and the
  cool-down elapses.
- **Kill an instance** — removing a backend from discovery and stopping it makes
  traffic drop it without request errors.

The smoke uses the same `grpc:echo` governance label the starter dials under
(`StarterGRPCClient.GovernLabel("echo")`) to configure the short-fused
eviction policy. Sibling examples: `../basic` (minimal direct call) and
`../governance` (timeout/retry, breaker and rate-limit hot reload).

## Run

```bash
./check.sh
```

No docker is required: all three backends run in-process.
