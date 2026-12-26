# starter-governance-sentinel Example

Demonstrates the fused path: sentinel-golang is selected as the **rate-limit
algorithm** of the resilience engine.

## What it shows

- The container wires the path: the ratelimit package contributes the shared
  `ratelimit.Factory`, starter-governance-sentinel contributes its
  `ratelimit.Provider` bean, and the resilience package contributes its
  `resilience.Manager` over the collected providers.
- A policy names the algorithm with `limiter: sentinel:flow`; the call still
  runs through the resilience engine, so the rejection is the engine's neutral
  `ErrRateLimited` — not a sentinel error leaking out.
- A budget of 2/s: three immediate requests admit two and reject the third.

## Run

```bash
cd starter/starter-governance-sentinel/examples/basic
go run .
```

Expected output includes:

```
sentinel limiter: 2 admitted, 1 rate-limited (budget 2/s)
SMOKE OK
```

## Smoke test

```bash
./check.sh
```

Exit code 0 means pass.
