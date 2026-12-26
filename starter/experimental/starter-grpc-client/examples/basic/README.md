# starter-grpc-client basic example

The smallest usage of the gRPC client starter: start one in-process Echo
backend, let the injected `*starter-grpc-client.Client` dial the `echo` service
through a single-endpoint static discovery backend, and make one direct call.

The IDL and generated code live in `idl/echo.proto` and `idl/proto`; the sibling
examples import that package instead of carrying their own copy.

Sibling examples cover the other topics: `../discovery` (service discovery,
load balancing and instance eviction/recovery/kill) and `../governance`
(outbound timeout/retry, breaker and rate-limit hot reload).

## Run

```bash
./check.sh
```

No docker is required: the backend runs in-process and the smoke asserts one
echo round-trip.
