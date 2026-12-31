# Project status: unreleased

[English](STATUS.md) | [中文](STATUS_CN.md)

Go-Spring is **not released yet**. The whole stack — `stdlib`, `log`, `spring`,
`cloud`, the starters and the tooling — is still being polished. APIs, package
boundaries and configuration contracts may change without a compatibility
period.

## Breaking changes are allowed

During this phase, **correctness and principle take precedence over backward
compatibility**:

- Prefer the design that follows the project's principles over one that keeps an
  old API alive.
- A large-scale breaking change is allowed when it removes a class of bugs or
  restores a boundary. Do not add shims, aliases or deprecation layers just to
  preserve an unreleased shape.
- When changing an API, update every call site in the workspace, the tests and
  the docs in the same change. The workspace must build and pass tests as one
  unit.
- State the reason in the change description: which principle or defect drove
  it, and what was removed. No compatibility note is needed for unreleased code.

Stability statements elsewhere in the docs — for example "the sacred core does
not take breaking changes" — describe the **post-release** commitment. They do
not apply to the current polishing phase.

When the project is released, the compatibility wording above will be replaced
by a versioning and compatibility policy.

## Status of Each Family

Status is recorded per family, not per individual starter. Every entry carries the date it was recorded, and **before you rely on one, you can check it against the current code first**. If an entry is past its date, then confirm it again and do not take it as the current state.

| Scope | Status (date recorded) | Basis |
|---|---|---|
| The server family, 15 starters with a `Server` interface | Aligned: each entry is built by a `Server` bean with the same name as the entry, and the starter registers no default implementation (all aligned on 2026-12-19, count re-checked on 2026-12-29) | `ARCHITECTURE.md` §6.5, `starter/DESIGN.md` §2.1 |
| The client family, 21 starters with a `Driver` interface | The Driver pattern: a `DefaultDriver` is built in. If `${driver}` is left empty, then the only candidate is used, and more than one candidate is an error (decided on 2026-12-16, count re-checked on 2026-12-29) | `ARCHITECTURE.md` §6.1 |
| Examples and smoke tests | All 257 example `main.go` files already use `smoke.Run` from `cloud/smoke`, and 7 of them, the long-running dubbo providers, still call `gs.Run` inside the callback (counted on 2026-12-29) | `ENVIRONMENT.md` |
| Inbound governance | The HTTP/RPC family is not wired in. Leave it for now: restored, not deleted (deferred on 2026-12-27) | `KNOWN_ISSUES.md` |
| Experimental area | `starter/experimental` has 21 modules. `cloud/experimental` has 5, which are batch, contract, loadtest, session and transaction. `gs/experimental` has 3, which are gs-gui, gs-k8s and gs-serve. The meaning is "the maintainers have not reviewed these yet" (counted on 2026-12-29) | `ARCHITECTURE.md` §6.9 |
| Docs | 4 files under `website/` still describe the old Driver configuration (counted on 2026-12-29). For paired documents the Chinese version is authoritative, and `PRINCIPLES_CN.md` exists in Chinese only for now | — |
| Dependencies and versions | `cloud` depends on unreleased packages in `stdlib`, so the modules that depend on `cloud` cannot get through `go mod tidy`. The version baseline has existing drift (2026-12-25) | `ENVIRONMENT.md`, `KNOWN_ISSUES.md` |

## Work in Progress and Open Decisions

This section answers "where the work stands and what is still undecided". It is not a defect list. Defects and known failures are in [KNOWN_ISSUES.md](KNOWN_ISSUES.md).

### Unfinished Framework Items (Left Over from the 2026-09-06 Extension Audit)

These are the **low-priority items that are still open** from the repository-wide "extension specialization" audit on 2026-09-06. None of them **blocks extension**. They are leftover polishing. **The 2026-10-06 re-check found that all of them still stand**, but some file paths have moved since then. See the note under each item.

- **F-5 `cloud/scheduling` has no bean seam**. `scheduling.Server.Run` calls `NewScheduler(s.Observer)` unconditionally. The constructor is private and there is no `OnMissingBean`. Distributed and orchestrated scheduling has been ruled out and handed to `starter-xxljob`. **The trigger is that a second in-process backend lands**. Only then should you add `Scheduler autowire:"?"`. Do not open an abstraction ahead of time for a single implementation.
  - *Note (2026-12-22).* `starter-scheduler` has been merged into `cloud/scheduling/starter.go` as `scheduling.Server`. It has a single implementation and no third-party dependency, so a separate starter is not worth it. `NewScheduler()` is still called unconditionally, so the item still stands.
- **The extension seam of `starter-grpc` is a package-level registry**. `RegisterBalancer` and its siblings go through package-level registration guarded by an RWMutex. They are registered at init time and read at wiring time, so they are shared across the whole process and cannot be composed per server. Compare redigo, which folds everything into a single wrap, and gin, which takes the bean shape. This is acceptable while the starter is experimental. **Before it is promoted, it should be changed to a bean seam.**
  - *Note (2026-10-06).* The original record named `UseUnaryInterceptor`, which **does not exist in the code**. A repository-wide search finds zero hits. What grpc actually exports is the family of interceptor constructors, namely `AccessLogUnaryInterceptor` / `LoadTest...` / `Fault...` / `Recover...` / `Metrics...` / `Tracing...`, each with a Unary and a Stream variant, plus `RegisterBalancer`.

- **F-6 Outbound concurrency isolation (client-side bulkhead) is not implemented** (2026-10-17). `Policy` has no `MaxConcurrent` / `BulkheadQueueDuration`, and the `serviceState` of `defaultExecutor` no longer holds a semaphore either. The bulkhead in the inbound `admission.Policy` is not affected. The executor used to carry a set of dead code that nobody called and whose `sem` was always nil. It was deleted on 2026-10-17.
  - *Why it was deferred.* The choke point is not the obstacle. Every governed outbound call converges on `chain.Executor.Execute`, and `serviceState` is already bucketed by the resolved rule key, which naturally supports "a different limit per downstream". The real difficulty is semantics:
    (a) **Reentrancy**. A→B→A deadlocks in waiting mode, and Go has no reentrant semaphore, so the default has to be fail-fast.
    (b) **A slot has to be held across all retries**, otherwise retries multiply concurrency.
    (c) The responsibility overlaps with the connection pool, which is `MaxConnsPerHost` / `SetMaxOpenConns`, and two layers of queueing make latency impossible to explain.
    (d) The sum of the per-key limits has no global bound, so it needs config validation or an optional global backstop.
    (e) There are no per-key in-flight / rejected metrics, so the limit can only be guessed.
  - *The vocabulary that is kept.* `chain.ErrBulkheadFull` and its mapping in the adapters are kept, because a backend that carries its own isolation rules, such as external sentinel rules, can still produce it.
  - *Trigger.* Do this when a real case appears where "one slow downstream drags down the caller's goroutines", or when there is a clear need to shed load per downstream with fail-fast.
  - *The minimal shape when implementing.* First a per-key fail-fast semaphore with no queueing by default. Then reuse `capability/bulkhead`, which `cloud/bulkhead` also shares. Then the order is bulkhead → rate → breaker, with the slot held across retries, then per-key metrics, and a global safety net only if it is needed. The queueing mode has to carry a deadline, and the docs have to state that it is not reentrant.
  - *Decision on 2026-12-05: no adaptive concurrency limit (gradient / Vegas).* An implementation that "replaces a configured limit with a latency signal" has only taken shape in Netflix `concurrency-limits` for Java and in Envoy's adaptive concurrency filter, which is an experimental feature. In the Go ecosystem there is only load-based active shedding, which is a different mechanism: go-zero shedding keys on CPU, and Sentinel system rules key on load/CPU/RT. None of kratos / go-zero / kitex / dubbo-go has gradient-style concurrency control. So when this item is triggered, it still follows the "minimal shape" above and builds a static fail-fast bulkhead, and adaptive concurrency is not on the plan. If it is ever done, making the limit an observed quantity is the right shape, but in-flight / latency metrics have to come first.

- **F-7 The destruction order of a `gs.Lazy` slot is not guaranteed** (2026-11-21). When `Lazy[T]` is resolved, which is Step 3 of `injecting.go`, the target is constructed and populated through `getBean`, but `lazyRef` does not record the bean that holds the slot. So `beanDepMap` has no `owner → target` dependency edge, and `getSortedDestroyers` puts no constraint on the order in which the two are destroyed. The consequence is that if the `Close` of the holder, or of the bean it was injected into, depends on this lazy dependency, then it may run after that dependency has already been destroyed.
  - *Why it was deferred.* A slot expresses exactly the kind of dependency that is "not needed at construction time and only used at run time", and the vast majority of `Close` methods only release their own resources. There is no real case so far.
  - *The shape of the fix.* Add an owner to `lazyRef`, which is a `*gs_bean.BeanDefinition`. After a successful resolve, call `stack.beanDepMap[owner].dependOn(target)` so that the destroy ordering covers this edge.
  - *Trigger.* A real code path appears where the holder's `Close` needs to access its Lazy dependency.

- **F-8 The health probe of the discovery client covers only one endpoint at a time** (2026-11-24). `Client.Probe` picks one endpoint directly and sends it a PING, without going through the governance chain. When discovery has several endpoints, the readiness answer is "the endpoint that was picked is alive". And because `Pick` skips endpoints that have already been removed, the probe always hits a live one. What it verifies is "there is still an endpoint to pick", not "the endpoint population is healthy".
  - *Why it was deferred (decision on 2026-11-24).* The survey concluded that the client-library camp, which is Lettuce/Jedis/go-redis, does no active full-population probing at all and relies on topology refresh plus passive evidence instead. Probing the full population is what the proxy and service-mesh camp does, meaning Envoy's per-host active health check plus the HDS subset plus the no-traffic slowdown. That is an enhancement, not a gap in what a client library is normally expected to have. The probe's settle counts on the arm like ordinary evidence does, and when the periodic probe rotates onto a bad endpoint it can still be removed. The remaining defect of the single-endpoint probe is that under low traffic the other bad endpoints do not collect enough evidence.
  - *Scenarios where doing it would help.* During low-traffic hours several bad endpoints need to be removed quickly, or an active recovery check is wanted "before the endpoint is put back into rotation", which is the main job of Envoy's active health check.
  - *The minimal shape when implementing.* Keep the semantics of `Probe` as a single round, untouched, with readiness reporting "can this serve". Add a long-interval `ProbeAll` sweep that reads the resolver's current snapshot, runs one probe round endpoint by endpoint, and calls `Complete` with the result. Copy Envoy's no-traffic interval for the interval tiers, so that endpoints carrying business traffic are probed less often. Put it in the loadbalance layer, which is family-neutral, and not in the redis family.

- **F-9 The architecture rules are not enforceable (no ArchUnit-style check has been written)** (2026-12-05). The layering and prohibitions in `ARCHITECTURE.md` are upheld by doc discipline, by `go test` and by the example smoke tests. Among them is a batch of rules that a machine can decide but that have not gone into `go test`: foundation, which is `stdlib`/`log`, imports no third-party package. `spring` imports only `log`/`stdlib`. The packages in `cloud` that import `spring` == {resilience, loadbalance, clientfault, serverfault, governance}. A starter does not import another starter, and `cloud`/`spring` do not import a starter. A capability package does not import the controlplane root. The set of starters that each `examples/basic/main.go` blank-imports == the set of `go-spring.org/starter-*` that its `go.mod` requires, which is the whole class of "the configuration did not take effect" problems.
  - *Why it was deferred (user decision on 2026-12-05).* The current docs, the existing unit tests and the full smoke run in the already-landed `scripts/check-examples.sh` already cover most wiring mistakes, so the payoff of a new tool surface and its CI wiring is not worth it for now.
  - *Trigger.* One real incident occurs where the layering or a prohibition was written down, the code violated it and nobody noticed for a long time. Or the import whitelist is about to get its fifth exception.
  - *The minimal shape when implementing.* `scripts/archtest`, which is a `package main` run with `go run` in the same style as `bomtool`, runs `go list -deps` on every workspace module and asserts each of the points above. The precedents are ArchUnit, `go-arch-lint` and fitness functions. About 300 lines, a one-time investment.

- **F-10 The adaptive retry budget is not implemented (the static `RetryBudget` is the fallback)** (2026-12-05). `Retry.RetryBudget` is a static in-flight cap shared across services, an `int` where 0 means off. It can prevent "retries filling the thread pool", but it cannot prevent a **retry storm**: the downstream slows down → every request times out → every request retries → downstream traffic ×(1+MaxRetries) → it gets slower. gRPC's `retryThrottling`, which is a token bucket that refills `tokenRatio` on success, Envoy's `retry_budget`, Finagle's `RetryBudget` and Kitex's RetryBreaker all make the budget a feedback quantity driven by the success rate. kratos / go-zero / dubbo-go only have a static `retries`. This is a capability of the RPC infrastructure layer, not a standard part of a Go application framework.
  - *Why it was deferred (user decision on 2026-12-05).* There is no real retry storm case in the repository. The static budget already covers what most frameworks actually need.
  - *Trigger.* A real case appears where "retries make the downstream slower", or there is a clear need to shrink the retry volume automatically according to downstream health.
  - *The minimal shape when implementing.* Change `RetryBudget` from `int` to `{MaxTokens, TokenRatio}`, which is a breaking config change. Then a per-service token bucket: a success adds ratio, a retry subtracts 1, and when there are not enough tokens the retry is abandoned and `ErrRetryBudgetExceeded` is recorded. The precedents are gRPC `retryThrottling` and Google SRE "Adaptive Retry Budgeting".

- **F-11 The convergence to "one expression language" has not been done (ANTLR is kept)** (2026-12-05). A correction from the re-check: gs does not in fact have two parallel expression languages. Field value validation, which is `expr:"..."` in `conf`, and bean conditions, which is `gs_cond.EvalExpr`, are already the same expr-lang. What the ANTLR parser in `log/expr` parses is **the inline construction syntax for log configuration values**, which is `appender! = "FileAppender { path = ..., level = ... }"` and is expanded by `log.RefreshConfig` into a flat map. It is neither a filter syntax nor an evaluation language.
  - *Why it was deferred (user decision on 2026-12-05).* Merely dropping the ANTLR dependency, which would take a handwritten recursive-descent parser of about 100 lines, does not pay enough. Unifying the configuration language would move parsing up into `spring/conf` or the starters and change the configuration model, which is a large change with no consumer asking for it.
  - *Trigger.* The third-party dependency of `log/` becomes a real problem, whether for supply chain, binary size or auditing. Or the configuration model is being replaced anyway and the convergence can ride along.
  - *The minimal shape if it is done.* Option A first: keep the `!Type{...}` syntax unchanged, replace ANTLR with a handwritten parser, and let foundation go back to zero third-party dependencies. Option B, which is to move log configuration to nested conf binding, is only considered when the configuration model is replaced.

- **F-12 Mechanism-type starters without `starter.Component` (C5) — closed on 2026-12-30.** The 6 config-center starters (`apollo`, `consul`, `etcd`, `k8s`, `nacos`, `vault`), `starter-governance-sentinel` and `starter-gateway` now declare `starter.Component` with a `ConfigSchema` summary, so `/components` lists them. They stay in `check-schemas.sh`'s MANUAL list: `schema.json` remains hand-written, and the script validates the declaration only (`gs-schema -json`).
  - *Why the files stay hand-written.* They carry `default` values, which the static `schemaLiteral` in gs-schema does not read, and the gateway route map uses `additionalProperties`, which has no field in `starter.Schema`. Generating them from the declaration would lose both.

---

### Pending Product / Adapter Items

The following items are not defects. They are product decisions that are **not yet decided or are blocked by the environment**. They used to live only in session memory, and they are moved here as a long-term record.

- **Seata AT adaptation: two pending items** (2026-12-01, commit `f615ea691`). First, the TC smoke test is stuck behind the docker proxy and has not gone through. Second, the seam for XID across processes and across frameworks has three candidate designs and none is decided, and the leaning is toward a `propagate.Marker` composition. The AT data source registers with the TC synchronously as soon as it opens, and if the TC is not online the bean fails to construct.
- **Object storage keeps only `starter-s3`** (conclusion of the 2026-12-01 survey, waiting for the user to decide). TOS, OSS and COS can all go through the S3-compatible protocol, and a separate Azure Blob adapter is not worth it. The suggestion is not to onboard any other vendor. Anything new goes through an S3-compatible provider.
- **The Redis load-test isolation goal is not implemented** (scope waiting to be decided). The idea is to keep a spec table keyed by command word, let `traffic.Kind` trigger a declarative rewrite, and add a prefix to the test keys. The TTL on write commands only takes effect natively for the SET family. Everything else relies on a sweeper to cap it at 4h.
- **Three experimental groups are already scheduled to graduate**: gRPC / OAuth2·JWT / transactions. They are already scheduled, so do not push for them or nominate them again.
