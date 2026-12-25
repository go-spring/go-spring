# starter-trpc Retry and Hedging Example

tRPC-Go's two request re-issuing strategies, both from the `slime` plugin and both configured in
`trpc_go.yaml`: **retry**, which waits for a failure, and **hedging**, which starts another attempt
when the first is slow. The policy is selected by callee method, so the two RPCs in `greet.proto`
each get one.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. Retry is selected by error code.** `retry1` names `31` (`RetServerSystemErr`) as retryable,
so `Greet` answers 31 twice and the client's third attempt succeeds — the application only sees
the success:

```yaml
retry1: &retry1
  max_attempts: 3
  backoff:
    linear: [10ms, 50ms]
  retryable_error_codes: [31]
```

When `retryable_error_codes` is omitted the four framework codes are retried: 21, 111, 131, 141.

**2. Hedging does not wait for a failure.** `hedging1` starts a second attempt after
`hedging_delay` while the first is still in flight; the first successful response wins and the
rest are cancelled. It is for long-tail latency, not for errors:

```yaml
hedging1: &hedging1
  max_attempts: 3
  hedging_delay: 30ms
  non_fatal_error_codes: [31]
```

`Hedge` sleeps 150ms per attempt, so with a 30ms delay three attempts reach the server for one
call, and the caller still waits only for the first answer.

**3. Retry and hedging are mutually exclusive per policy.** Set one of `retry` or `hedging` under
`retry_hedging`; setting both makes slime use hedging. `retry_hedging: {}` disables the policy
for that method.

**4. The filter and the plugin come together.** Import `trpc-filter/slime` for its side effects,
name `slime` under `client.filter`, and put the config under `plugins.slime.default`. The same
`client` block is read twice: the framework takes address and timeout, slime takes the policies.

**5. Order matters with other filters.** A filter placed before `slime` sees one call; one placed
after it sees every attempt. The example has no other client filter, but this is what to think
about when adding metrics or tracing.

## What the self-test asserts

- `Greet("flaky")` succeeds, and the server saw exactly **3** attempts for it;
- `Hedge` returns with the server having seen **at least 2** attempts, in about one attempt's
  latency rather than the sum.

Note that retry must only be used on idempotent calls — the example's `Greet` is a read.

## Layout

- `idl/greet.proto`: two RPCs, one per policy
- `main.go`: the handlers and the self-test
- `trpc_go.yaml`: the two policies, the client block and the slime plugin config

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-trpc/examples/retry
go run . -manual
```

Call `trpc.helloworld.greet.GreetService/Greet` on `127.0.0.1:8012`; `Greet` with a request
whose `name` is `flaky` needs three attempts, `Hedge` answers after one slow attempt.

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.
