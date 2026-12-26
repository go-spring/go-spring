# starter-http-client / example-load

Load-test binary for starter-http-client. It runs an in-process HTTP backend
(no docker), wires a declarative http-client against it, and drives GETs through
the shared `cloud/experimental/loadtest` harness.

## Run

```bash
./check.sh                                   # no docker needed — builds and runs
go run . -concurrency=8 -duration=5s         # or run directly
```

## Notes

- For http-client, `resilience.*` / `fault.*` are **not** bound under the instance
  prefix: they live in the governance rules document, matched by the client's
  service label. The instance Config carries only transport knobs (addr, tls, …).
  Governance rule hot reload is demonstrated by the sibling `../governance`
  example.
