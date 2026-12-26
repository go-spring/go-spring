# starter-http/client basic example

The smallest declarative HTTP client walk-through: declare the interface in
`idl/greet.idl`, generate the client into `proto/`, and call one fixed backend
through the `direct` instance configured in `conf/app.properties`.

Sibling examples cover the other topics: `../discovery` (service discovery and
load balancing), `../governance` (timeout/retry, breaker and rate-limit hot
reload), `../observability` (trace propagation and actuator metrics) and
`../load` (load test).

## Run

```bash
./check.sh
```

`check.sh` starts an in-process backend on `127.0.0.1:9471`, runs the example
and asserts the direct call round-trips.
