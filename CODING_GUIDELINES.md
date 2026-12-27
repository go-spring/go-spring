# Go-Spring Coding Guidelines

This document defines the coding principles, idioms, and conventions for the Go-Spring project. All contributors must follow them when modifying or adding code.

---

## 0. Simple Over Clever

- **Clarity first**: Aim for clear, intuitive, maintainable code; reject show-off tricks.
- **Avoid over-engineering**: No excessive abstraction or implicit behavior; complexity should come from the problem itself, not the implementation.
- **Reader-friendly**: Pick the most direct, understandable approach; write for the reader, not the author.
- **Rewrite rule**: If an implementation needs extra explanation to understand, rewrite it in a simpler way.

## 1. Package and Design Principles

- **Single responsibility**: Each package focuses on one functional area — small and focused, easy to test and maintain.
- **Visibility control**: Strictly separate public APIs (`PascalCase`) from internal implementation (`camelCase`); expose what is necessary, hide the internals.
- **Usable zero value**: Guarantee zero-value safety via defaults, lazy initialization, or internal fallbacks; avoid "panic when uninitialized".
- **Avoid global state**: Don't use global variables; obtain configuration, singletons, and clients through Go-Spring's IoC/DI injection.
- **Startup-time injection**: IoC/DI wiring completes at startup; don't introduce runtime dynamic injection.
- **Register beans through constructors; export interfaces with `.As[T]()`**: pass `gs.Provide` a constructor that returns the concrete type (e.g. `gs.Provide(newCouponTCC)`), not a pre-built instance carrying state. Export interfaces with `.As[T]()` (e.g. `.As[rm.TwoPhaseInterface]()`, `.As[gs.Rooter]()`); `.As[T]()` only appends to the bean's exported types and leaves its concrete type intact, so an interface-exported bean is still injectable by its concrete type — this matters most when exporting multiple interfaces. Pre-built instance beans lose their state when `Clone()` returns a zero value under tests or repeated container runs; constructors give every run a fresh instance.
- **Explicit bean conflict resolution**: Beans of the same name and type must not rely on implicit override; select explicitly via mutually exclusive conditions (`Condition`).
	- **Prefer default bean names**: When registering a bean with `gs.Provide`, do not pass an explicit name unless the bean must be resolved by that name (multi-instance config matching, disambiguating same-type beans, etc.). In all other cases, let the container assign the default name.
	- **Effective config is a pure function of (entry properties, compiled-in defaults) — never of container contents**: A selection key (an entry's `${driver}`, `${discovery}`, …) left empty may resolve to a stable default — the single candidate, which in the default setup is the bundled implementation — but the moment a second candidate exists the resolution would depend on what the container happens to hold, and that is where it must fail, naming the candidates and the entry, rather than pick. Do not replace this with "every entry must set the key": a value pasted from a template is not a decision, and when the environment later changes (a company driver is contributed) those explicit values silently keep every entry on the old implementation — the conflict error is what forces the re-decision at the moment it matters. Make the key required only when omission is itself likely a mistake (no bundled implementation, nothing to default to); then zero candidates must fail too, not resolve to nil. "Candidate" means registered `.As[…]()` under that type — an unregistered implementation does not count and must not raise the conflict (2026-12-16).
	- **A family-level default is a property, not a registry rule**: when the empty-rule error would force the same value onto every entry (an organization's driver for all its clients), add a family-level selection key (`spring.<family>.default-driver`) rather than making the key mandatory and rather than letting a bean's presence change the default (`OnMissingBean`-style). Precedence entry > family > empty rule; it stays a pure function of properties, greppable and diffable; express it as the entry tag's default reference (`${driver:=${spring.<family>.default-driver:=}}`) so the binder does the inheriting. Keep it to selection keys — never a bucket of shared values. Hide the key from the binder with a `flatten.WithoutMapKey` view rather than teaching `BindEach` to skip (`starter/DESIGN.md` §2.2; on every client family with a Driver since 2026-12-16 — a family whose prefix is a table shared by several backends puts the key on the implementation's own root instead — `${spring.kafka.producer.default-driver}` — never in the shared table).
- **Starter first**: Before wiring an external component (Redis / MySQL / Kafka, etc.), check whether `starter/` already provides one; reuse it instead of writing initialization from scratch.

### 1.1 Extensibility and Extension Points

Extensibility is a judgment call, not a reflex. It lives in tension with Section 0 (Simple Over Clever) and Section 7 (YAGNI): a speculative extension point is over-engineering, while a missing one forces a rewrite later. Resolve the tension with a threshold, not a slogan.

- **Leave a seam only when it crosses a line — otherwise don't**: One-off internal logic gets no extension point. Add one only when **any** of these holds: (a) it's part of an outward contract that other modules or downstream projects depend on; (b) a second implementation is already foreseeable (a second backend / driver / strategy), not merely imaginable; (c) users are expected to replace the default behavior. Absent these, write the direct implementation and refactor when a real second case arrives.
- **When you do open a seam, keep it single and narrow**: Open the one widest seam for a concern (e.g. `RoundTripper` for HTTP) rather than cutting extension points at several layers, and expose only the minimal method set needed to swap the implementation. Narrower is easier to implement and harder to misuse.
- **Framework code plays by stricter rules**: The above is the *application-level* stance. Go-Spring itself (`stdlib/` / `spring/` / `starter/`) is a framework that must serve every scenario, so there extension points are *mandatory* and built-ins must ride the very seams they expose. That duty, and the catalog of accepted extension-point shapes (driver registry, seam interface, Provider/Contributor, functional hook), live in the framework's `ARCHITECTURE.md` §5 and `starter/DESIGN.md` §2 — reuse those shapes rather than inventing a new mechanism.

### 1.2 Abstraction Ownership and Configuration Seams

- **Abstractions belong to the consumer, not the implementer**: Define an interface on the side that uses it (or in a neutral `stdlib` package), never in the implementation package; implementations depend on the abstraction, not the reverse.
- **Program to interfaces at API boundaries**: Public API parameters and fields take interfaces or function types where substitution matters, so callers can inject stand-ins and tests can inject fakes.
- **Configuration is an extension point**: Multiple implementations of one capability share a single config prefix (`spring.kafka`, `spring.lock`, …); switching implementation changes only the `import`, never the config keys or business code.
- **Fail fast at the seam**: Selecting an unknown driver / implementation must error at startup, never silently fall back to a default.
- **Whoever declares configuration owns its consequences**: The framework adds no safety valve for a configuration mistake — no hidden cap, no automatic disabling. A non-idempotent call simply must not declare retry; the only permitted narrowing is an explicit caller-side marker such as `resilience.NoRetry(ctx)`.
- **Defaults must carry meaning**: In a `value:"${...}"` tag, write a default (`${key:=...}`) only when *omitting the field is itself a valid configuration* — a catch-all, a disabled switch, an empty set. "The zero value happens to be legal in one branch" is not enough: if omission is more likely a mistake, spell the field `${key}` and let binding fail, and have the document state an intentional empty explicitly (`key: ""`) rather than arrive at it by omission (2026-10-24).
- **Validate each field first, then the object**: Any constraint on a single field that `expr` can express belongs in that field's `expr` tag, so it fails at bind time and names the path. Express it as: required/non-empty `$ != ''`; enum `$ in [...]` (use `lower($)` when the consumer is case-insensitive, `string($)` for a named string type); range with a comparison; collection non-empty `len($) > 0`. Write a range only when the docs or the consumer state that domain — sentinels such as `-1` meaning "unlimited" are meaningful and must not be rejected. Implement `Validate() error` only for what a per-field expression cannot see: cross-field rules, object integrity, values that arrive as Go literals or control-plane payloads instead of config, and single-field constraints expr cannot express (e.g. a power-of-two count). A `Validate` method is not a reason to omit the field's `expr`; the two compose rather than substitute (2026-10-24).
- **Registerable vocabularies get no enum expr**: When the accepted values come from a runtime registry (`RegisterSpanExporter`, a load-balancer strategy, a document-format reader), an `in [...]` expr would reject every implementation the user registers. Extensibility wins over binding-time enumeration (2026-10-24).
- **Silent fallbacks are the highest-priority expr**: An enum whose unknown value is silently treated as a default (a scope typo injecting faults into the wrong traffic, an unknown algorithm falling back to token bucket) must be caught by `expr`; that is exactly the failure a binding-time check exists to prevent (2026-10-24).
- **An identity passed as an argument is opaque to its receiver**: The `name` a client `Driver` constructor receives is the config entry's map key. Use it for logs, errors, labels and pass-through; never branch on it and never read configuration back by it — per-instance differences go through `Config`, another implementation goes through the `${driver}` key. A branch on an identity argument is configuration hard-coded into code, and it breaks silently the moment the entry is renamed. Full statement in `starter/DESIGN.md` §2.2; guarded by `scripts/check-driver-name.sh` (2026-12-16).

### 1.3 API Evolution and Backward Compatibility

- **Internal code: change it outright**: For non-exported code and code not yet consumed outside its module, just change it. Don't keep renamed `_vars`, re-exports, or `// removed` comments as compatibility shims (mirrors the root `CLAUDE.md` rule).
- **Outward contracts: change with care**: An exported API that downstream projects depend on is a contract. Prefer adding over breaking; evaluate blast radius before a breaking change.
- **Deprecate, don't ambush**: When a stable outward API genuinely must go, mark it with a `// Deprecated:` comment pointing to the replacement and allow a transition window before removal. This deprecation flow applies only to published stable APIs — it is the deliberate exception to "change it outright" above, not a contradiction of it.

### 1.4 The Shape of a Cross-Cutting Concern

Choose the shape by asking whether the concern needs to *do something after* the call, or *own the call's lifetime*:

- **Before-only, may short-circuit** → a plain function, called on the first line of the method (e.g. `security.Require(ctx, "orders:write") error`).
- **Anything after the call** (commit/rollback, recover, timing, restoring state, rewriting the response) — including `@AfterReturning` / `@AfterThrowing` concerns like "emit on success" / "report on failure" → a wrapping decorator `func(cfg) func(ctx, proceed) error`, or a middleware chain.

Decide by "is there work after the call", not by "Java writes it as AOP". A wrapper is ordinary function nesting — it does **not** justify a shared interceptor-chain protocol (see `ARCHITECTURE.md` §6.3). The cost is real either way: the functional form is opt-in, so forgetting it at the top of a method silently loses the guard; the wrapping form is enforced by construction. A "must never be missed" concern should consider the wrapping form even if it is purely a precondition (`Require` is a deliberate acceptance of the functional form's cost).

### 1.5 Audit Criteria

Criteria for reviewing whether an existing abstraction / API / seam should exist. These resolve the ambiguities the rules above leave open.

- **"An extension point needs two real consumers" applies only to protocols / interfaces / seams.** Leaf APIs aimed at application code (composition helpers, sentinel errors, convenience functions) cannot be judged by an in-repo grep — their target consumers are, by definition, outside the repository (2026-08-26).
- **Documented boundaries are exempt — read the docs first.** A deletion of an API that any `DESIGN.md` / `README` promised is a broken contract, even with zero in-repo consumers; a verifier must read the docs before judging.
- **Deleting beats privatizing.** For an internal surface or a leaf API that is not promised as an outward contract, a zero-consumer exported surface is deleted outright; privatizing is the fallback that silently changes behavior. A pre-designed public API (a leaf API aimed at application code, a plugin SPI, a documented mechanism) is kept even with zero in-repo references — in-repo grep does not decide its fate (2026-12-26).
- **Merging parallel structures: check the semantic payload first.** A unified signature must not drop the semantics a closure carried.
- **The grep range must include `examples/`.**
- **"mirrors / keep in sync" cross-reference comments are a greppable drift signal** — mark them as a shared contract.
- **"An exception to the unified contract" first asks whether it carries tech-stack-specific semantics** (e.g. neo4j encryption determined by the URI scheme is a deliberate fork, not a dedup miss).
- **A claim that a wrapper overrides a user callback must first verify whether the inner escapes to the user surface** (construction-time wrapping + private fields = unreachable).
- **A docs sweep and its code migration must ship in the same PR.**
- **Completeness checks run in both directions**: external category → our vocabulary, every producer in the repo → vocabulary, and every vocabulary word → at least one producer. One direction alone misses orphans — a resource error that no classification arm consumes is invisible to a "did we cover every input?" sweep.
- **Subtraction is positive reconstruction, not a reverse audit**: to simplify, first list the invariants, then build the minimal model (nouns, ownership, state representation) and diff it against the current code. The burden of proof is on whatever is kept; reading consumers is only the final check.
- **Stop condition: one consecutive round with no surviving proposal is convergence.**

### 1.6 Function Parameters and Abstraction

Whether "too many function parameters = a bad abstraction" holds depends on **what the parameters are** and **which layer the function sits in**, never on a count. There is no "more than N is wrong" threshold.

- **The criterion: is this parameter a decision the caller must make on the callee's behalf at every call?** The more such parameters, the more internal decisions the callee has pushed outward — that is the abstraction leak. The most reliable signals are boolean flags in pairs (`a, b bool` where four combinations leave only three legal) and a function that cannot earn a truthful name (only `Do / Handle / Process` left). Many struct fields do not fall under this rule: that is "describing a thing", not "controlling a thing".
- **Judge by layer**: on an exported function / exported constructor / public API, parameters the caller must understand the internals to combine correctly are an abstraction problem and must be collapsed; on a private helper (one or two call sites, not exposed) many parameters are an acceptable trade-off — do not refactor just for the count.
- **Four kinds of many-parameter functions are not abstraction problems**: (1) generated code; (2) external interface callbacks (e.g. antlr `ErrorListener.SyntaxError`), whose signature the upstream defines; (3) native-API pass-through (e.g. `redis BLMove`, `rabbitmq Publish`), which follows the upstream signature and does not rearrange inherited flag pairs either; (4) assembly constructors (e.g. the messaging starters' `newConsumer(ctx, name, c, d, handler, runtime, mw)`), whose parameters are collaborators resolved from the container, not the caller's decisions.
- **Collapsing follows three fixed moves**: fold configuration items into one struct; compress a group of related collaborators into one named concept (a private deps / opts type, or a single bean); inject optional dependencies as nullable via `TagArg("?")` instead of adding a parameter. Functional options / builders only hide the parameters in syntax and do not count as collapsing.
- **The same signature repeated across starters is not this rule's target**: each starter staying autonomous with no shared assembly layer is a deliberate trade-off, guarded by `pool_test.go` in the config-center examples; do not extract a common deps struct to deduplicate — that creates implicit coupling between starters (2026-12-15).

## 2. Naming Conventions

- **Package names**: All lowercase, short and descriptive (`errutil`, `assert`, `gs`); no underscores or camelCase, and don't repeat the package's contents.
- **Identifiers**: Follow Go conventions — `PascalCase` for public, `camelCase` for internal.
- **Constants**: Use `UPPER_SNAKE_CASE`.
- **Error variables**: Predefined errors start with the `Err` prefix (`ErrNotFound`).
- **Interfaces**: Single-method interfaces end with the `-er` suffix (`Handler`, `Provider`); use descriptive nouns for large interfaces.
- **Variables**: Concise yet meaningful; avoid unnecessarily long names.
- **Plain domain nouns, not metaphors**: Type and field names use the word the domain already uses (`Effect`, not `Draw`); avoid metaphors and verb phrases. One concept keeps one word across types, fields, config keys and metric names.
- **Method receivers**: Short and consistent (1–2 letters); don't use `me`/`this`/`that`.
- **Boolean method names**: Prefer dropping the `Is` prefix — use the state adjective directly (`Enabled()`, `Healthy()`). Keep `Is` only when the remaining word cannot stand alone as a yes/no question without ambiguity (`IsLeader()` — `Leader()` reads like it returns who the leader is; `IsZero()`). Criterion: delete `Is` and see whether the name still works.
- **File names**: `function name + the instance qualifier the directory already expresses` → drop the qualifier. Criterion: keep the qualifier only when dropping it leaves nothing meaningful (`gorm.go` in `starter-gorm/`, `pprof.go` in `starter-pprof/`, `server.go` in `starter-oauth2-authorization-server/`) — that is the "package's main file" convention. Go gives special meaning only to `_test` / `_GOOS` / `_GOARCH`. Do **not** rename: `example-*/example.go` (`example` marks "runnable sample", not an instance qualifier), generated code (`pb/service.pb.go`, kitex `k-echo.go`, `service.triple.go`), or Go-idiomatic `cloud/<x>/<x>.go`. Renaming also updates the references in USAGE / DESIGN / README.
- **Property keys**: `kebab-case` — lower-case words joined by `-` (`dial-timeout`, `allowed-origins`, `ping-timeout`), at every level of the key; never camelCase, never snake_case. The Go field is the key's words in PascalCase (`PingTimeout` ↔ `ping-timeout`); only the key inside `value:"${...}"` is dashed. Acronyms fold to one lower-case word (`asset-base-url`). A `time.Duration` key carries no unit suffix (`timeout`, not `timeout-ms`; a unit suffix is only for a legacy numeric field). A boolean key is a state or a permission (`enabled`, `auto-save`, `allow-all-origins`, `skip-paths`), never `is-…` / `has-…` — the same criterion as boolean method names above. The rule covers exactly the `value:"${...}"` key space. Anything that lives on a URL is `lowerCamelCase` instead: the query parameters of a source string (`nacos://…?retryMs=2000`), of a DSN (`?parseTime=true`), of an HTTP API — ours or the driver's (a URL parameter is an untyped string, so a unit suffix is fine there: `timeoutMs`, `retryMs`). A name fixed by an external protocol or specification (OAuth2's `client_id`, a driver's own parameter) keeps that spelling; we never re-spell it. A rename updates README / USAGE / schema.json / example configs together (2026-12-01).

## 3. Code Formatting and Organization

- **License header**: Every source file must carry the Apache License header; see [LICENSE_HEADER](LICENSE_HEADER) for the template.
- **Standard Go formatting**: Strictly follow `gofmt`; the gate is `bash scripts/gofmt-all.sh --check`.
- **Import grouping**: exactly two groups — `standard library` | `everything else` (third-party and `go-spring.org/*` share one group), separated by one blank line, sorted by path within a group. This is plain `goimports` with no flags, so the tool owns it; do not hand-maintain a third "internal" group — in a multi-module repo "this repo" has no single boundary, and hand-made groups drift (2026-12-01).
- **Never hand-write an import line into a group**: after adding, removing or reordering imports, run `goimports -w <file>` (never `gofmt`, which does not regroup) and let it place the line. Note that `goimports` never merges existing groups — a single blank line pasted into the block leaves a third group that survives every run — so when a block looks wrong, collapse its blank lines first (`python3 scripts/import-groups.py <file>`) and then `goimports -w`. `gofmt-all.sh` runs both steps and its `--check` fails on either a hand-placed line or a third group, even when the file compiles (2026-12-18).
- **Function length**: Prefer small functions; a function should do one thing well.
- **Return values**: Group multiple business fields into a named struct (e.g. `Stats`, `Usage`). Keep a presence/validity boolean as the final return only when the value itself cannot express "no result" (`(T, ok)`, as in map lookups and type assertions); when the domain has a natural sentinel (e.g. `Usage{Capacity: 0}`, a nil pointer), use that instead of adding `ok`. `(result, error)` is unchanged.
- **Extraction**: extract a variable or function only when one of these holds — the name adds information the call site lacks, the logic is reused in two or more places, or the extraction makes it independently testable. Wrapping a self-evident expression (a no-op `func noopX() {}`, a pure forwarder like `containsName`) is noise; inline it. Constructors, functional options, interface-required methods and accessors are idioms, not extractions. Before adding a helper or a new API word, first ask whether an existing API can absorb the need by changing its semantics; a few lines of repetition are cheaper than a second name.
- **A forwarder is inlined however many call sites it has**: "the logic is reused in two or more places" does not justify a function whose body is one call with its arguments passed through unchanged, such as `func getBody(url string) string { return smoke.Get(url).Body }`. Such a function only gives the callee a second name, and a second call site is no easier to read than a direct call, so every call site writes the call itself and the function is deleted. Reuse earns a function when the call sites would repeat more than the call, for example when every call site would handle an error, close a body or supply a default. A wrapper that does any of that is a function in its own right, not a forwarder (2026-12-23).
- **Line length**: Reasonably compact; avoid overly long single lines, but don't rigidly cap line count.
- **Blank lines**: a blank line separates **paragraphs, not sentences**. Use one only at a phase or strategy change, never between branches, guards, or steps of one action.
  - Primary test (deletion): remove the line — would the reader merge two distinct ideas? If yes it stays; if not it is redundant.
  - Secondary test (heading): can the two adjacent blocks share one verb phrase? If yes, no blank line.
  - Typical phase boundaries: preconditions → main flow; setup → action → teardown; between mutually exclusive strategies (e.g. fail-fast / queue).
  - Never: between consecutive early-return guards (one "precondition" phase); between the calculations, `defer`s and calls of one action; between `if` and its `else`/`else if`; between cases of one `switch`; inside a short block (about 5 lines or fewer).
  - A comment belongs to the phase it explains: put the blank line **before** the comment, not between the comment and its code.
  - Count: a function usually has 0–3 blank lines; noticeably more usually means the function should be split. Never two consecutive blank lines; a blank line is not emphasis (use naming or a comment).
- **Code cleanup**: Delete obsolete code outright; don't keep commented-out dead code.

### 3.1 Passing Arguments

When a compound-expression argument meets **any** of the following, extract it into a semantically named variable before passing it in:

- **Multiple nesting levels** (≥2 levels — splitting makes each step's intent clear).
- **Reused** (≥2 times — deduplicate along the way).
- **Naming adds information** (the expression alone doesn't reveal the business meaning).

Single-level calls used only once with a self-explanatory function name may stay inline; forced extraction only adds noise (echoing "reader-friendly" in Section 0). For example, keep `fmt.Sprintf(..., strings.ReplaceAll(name, "/", "_"))` inline; split `path.Dir(filepath.ToSlash(strings.TrimPrefix(file, "./")))`.

This section covers only how arguments are written at the call site; how many parameters a function should declare is §1.6.

### 3.2 In-File Code Organization

Goal: readable top to bottom in one pass, minimizing jumps.

Must follow (raised in review):

- **A type forms one section**: A type + its methods + private helpers that serve only it are placed contiguously, with no unrelated functions in between.
- **Place helper definitions nearby**: Small functions used only in one place, and dedicated constants/variables, sit next to their user rather than floating to the top of the file.
- **On ownership conflicts, favor the type**: When a helper is used both by a type's methods and by other functions, put it in that type's section.
- **A declaration lives with its consumer**: an operation's system / access tag / operation declarations stay in the file that declares the call; do not create a shared `observe.go` for them. The test file follows the file it covers.
- **Extract a whole section into a same-named new file when it meets any of**: independently testable, reused in multiple places, or noticeably exceeding one screen.
- **In starter modules, `starter.go` is the single home of the gs registration**: the `init()` with its `gs.Module`/`gs.Bean` wiring, plus the supporting pieces (config-binding structs, Source/Client implementations), default to living in `starter.go` — don't split parallel per-topic files like `governance.go`; split only when a section grows large enough to stand alone (previous bullet) or for a special reason; extract config-binding structs into `config.go`. Within the file, put `init()` first (right after imports) so readers see the registration entry before the implementation details. Bind constructor config directly through an injected parameter (`func(c xxxConfig) (...)` + `gs.TagArg("${...prefix...}")`) instead of a separate `conf.Bind` step. Write the `gs.Provide` / `gs.Module` chain inline at the call site — do not extract registration helpers, even when they repeat (2026-12-12).

Preferences (exceptions allowed):

- **Roughly top-down**: Entry points / main flow first, details later.
- When conflicting with Go idioms (bottom-up, consolidated const blocks), prefer project consistency.

This rule can't be checked automatically; it's a writing and review orientation, not a hard gate.

## 4. Error-Handling Philosophy

The project uniformly uses the **dual-semantic error-wrapping pattern** of `stdlib/errutil`:

> **Project rule**: Don't construct errors directly with `errors.New`/`fmt.Errorf`; always wrap through `errutil`.

- **Explanatory wrapping** (`errutil.Explain`) — adds business semantics: `errutil.Explain(err, "failed to connect to database")`. Wrapping an existing error keeps the message byte-for-byte (`fmt.Errorf("%s: %w", msg, err)`); constructing in place uses `errutil.Explain(nil, "component: detail")` (nil degrades to `fmt.Errorf`).
- **Sentinel exception**: `var ErrX = errors.New(...)` keeps `errors.New` (there is no sentinel constructor in `errutil`). To add detail onto an existing sentinel, use `errutil.Explain(Sentinel, "detail %q", x)` — the message order changes (`errors.Is` is unaffected), so grep for tests that lock the order before changing.
- **Do not use `errutil.Stack`** — its `>>` is call-path semantics and appears only in layout templates, `log/plugin.go`, and the IDL parser. Do not use "consistent with other examples" as an excuse to fall back to `fmt.Errorf`; when you meet non-compliant old code, the direction is to convert it to `errutil`.
- **Fail fast, return early**: Return business errors as early as possible; for unrecoverable programming errors during initialization, panic directly.
- **Panic vs error at construction (2026-12-26)**: a constructor whose parameters are typed programming values enforces its preconditions with panic (non-positive duration, nil required collaborator, empty required name — the same way `time.NewTicker` panics); an entry point that parses external data (configuration strings, cron expressions, files, network payloads) returns an `error`. Callers validate configuration-derived values before passing them to a panicking constructor. The line is "where the bad value comes from — code or external input", not "never panic" or "always return an error".
- **The boundary of defensiveness (Go-Spring)**: what matters is *where* the defence sits, not panic versus error — both are acceptable, chosen by context.
  - **Establish validity at construction**: validate and reject configuration, dependencies and arguments at startup or construction. External configuration errors return an `error` so startup fails (`conf.Validator`, `gs.Module` setup, bean constructors); a violated internal contract may `panic`. Once constructed, the type's invariants hold.
  - **Non-constructor code does not defend**: methods and call paths assume the receiver, arguments and constructed objects are valid. **Never nil-check the current receiver**; do not re-validate configuration already validated at startup; do not silently fall back for impossible states.
  - **An optional dependency is checked once by its holder**: nil means "no such object"; the holder checks it once before use (e.g. `if st.bulk != nil`) instead of copying nil checks into every method of the object.
  - **Expected runtime failures** (downstream timeouts, IO, peer errors) return an `error` and let the caller decide retry/fallback.
  - **Forbidden**: defending against impossible callers; repeating the same validation at several layers; default-allow, swallowing an error, or returning a zero value as success — these bloat the code and hide the real bug.
- **Preserve the unwrap chain**: `errutil` internally guarantees `%w` semantics, fully supporting `errors.Is()`/`errors.As()`.
- **Sufficient context**: Error messages should carry enough context to locate the source.
- **Panic recovery reports through `stdlib/goutil`**: `OnPanic func(ctx, PanicInfo{Panic, Stack})` is a single-slot function pointer (direct assignment replaces it, last writer wins) — do **not** build a chained `RegisterOnPanic`. `goutil.ReportPanic(ctx, r)` is the public reporting entry for an already-recovered panic, and `goutil.SafeRun(ctx, f)` routes a panic through the normal error path. New recover points always use `ReportPanic` / `SafeRun`; `stdlib` must never import `log` (the bridge is `log` assigning `goutil.OnPanic` in its own init).

## 5. Log and Metric Leveling

### 5.1 Log Leveling

- **Every key action node gets a log line**: state transitions, lifecycle events, and cross-boundary actions all leave a trace — the difference is only the level. The rule is not "too frequent to log" but "frequent means a quieter level".
- **Arrange by level**: successful high-frequency access records at `Debug` (off by default, opened when investigating); rare normal flow (startup, elected, config refresh) at `Info`; abnormal but self-healing/degraded at `Warn`; failures needing human intervention at `Error`. The level carries the consequence; the fields carry the dimensions.
- **Graduated detail by level**: `Info` tells the story in milestones (startup, wiring start/end, readiness, shutdown) and stays readable; `Debug` adds the surrounding step-by-step processing; `Trace` is the finest internal detail. Never dump per-item work into `Info` just because it happens once at startup.
- **Heavy diagnostic traces get their own switch**: a decision trace that is too verbose for default `Info` but needed after an incident (e.g. the container's per-bean wiring decisions under `_app_bean_wire`, gated by `GS_BEAN_WIRE_LOG`) is not tied to the `Debug`/`Trace` levels. Gate it with an explicit global switch (an environment variable set at launch, off by default); when on, log it at `Info` under a dedicated tag so it is independent of the global level and can be routed to its own file.
- **Structured first**: keys share names and dimensions with the metrics/spans; messages go in the `msg` parameter. Pure-dimension access records may omit the message text, but failure event lines carry both the `log.Err` field and the `msg` parameter.
- **Log only what has diagnostic value**: whether to log an event, its level and its fields are one decision — every item must earn its place by making troubleshooting faster. Near-constant per-instance values (the one `addr` / bean name / config blob) are not logged; redundancy is added only when a line cannot be understood out of context, and when unsure the default is not to add. A component uses its own `log.RegisterAppTag`; never log while holding a lock.

### 5.2 Which Nodes Must Report Metrics

One-line criterion: **logs answer "what happened"; metrics answer "how much / how long / how is it right now"** — a node that needs trending, rate calculation, or alerting must have a metric. Three shapes:

- **Operation nodes** (per-request/per-message cross-boundary actions): `<family>.operation.total` + `<family>.operation.duration` with an exclusive status axis (summed over status = the operation count, no double counting) and explicit duration buckets.
- **Event nodes** (rare but semantically major state transitions): a dedicated counter named after the event itself (`lock.lost.total`, `loadbalance.endpoint.suspension.total`) — not the total/duration template; an event is not an operation.
- **State nodes** (where "how is it right now" matters): a gauge (`messaging.operation.active`, `config.refresh.last_success_timestamp`, `resilience.server.bulkhead.usage_ratio`).

An effect already carried by a call outcome is not reported again as state: an outbound protection refusal is `resilience.error_type=circuit_open` on the call counter, not a separate breaker gauge.

Dimension discipline: unbounded cardinality (keys, addresses, destination values) never enters a metric — spans and logs only. The status axis carries the outcome. Pure low-frequency config-change events (e.g. governance policy applied) are fine with a log line alone.

## 6. Documentation and Comments

- **Enforce contracts by mechanism before documenting them**: if a type, wrapper, or shared implementation can make a contract hold automatically (an idempotent close via `sync.Once`, a closed pool returning its sentinel error), put it in the mechanism. Document only what the language or API cannot express (e.g. "a shared bean is closed by the container, not by application code"), and write it at the contract's home — the interface, constructor, or package comment, not only in consumer comments (2026-12-26).
- **Package docs**: Every public package must have a package comment explaining "what", "why", and use cases, without dwelling on implementation details.
- **Function docs**: Every exported function must have a comment — description, parameters and return values, error conditions (if any); complex cases may include examples.
- **Self-documenting code**: Use clear naming and simple structure so the code explains itself; don't add unnecessary comments.
- **AI-collaboration comments**: When you need to constrain AI behavior, add special comments, e.g. `// AI: do NOT refactor this function`.
- **Comments describe the current contract only** — not history, positioning, or analogy. Delete clauses like "historically it was", "same shape as package X", "following the X pattern"; keep the behavior contract itself (2026-08-30).
- **No per-method comments on interface implementations** (e.g. `propagate.Carrier`, otel `TextMapCarrier`): the contract is written at the interface, so repeating it at the implementation is describing implementation. A type-level doc saying "which adapter this serves" is enough (2026-09-29).
- **File comments are separated from the `package` clause by a blank line.** A comment explaining "this file" (first line shaped like `<file>.go is/xxx`, `This file ...`) must be split from `package` by a blank line, or the Go toolchain treats it as the package doc comment. Only `// Package X ...` / `// Command X ...` sit directly above `package`. Both forms compile; this is the doc-attribution rule (2026-10-05).
- **Every exported semantic struct field gets its own doc comment**; the type's doc comment keeps only a one-line overall positioning (2026-09-03).

### 6.1 README Files and Structure

- **The Chinese README is `README_CN.md` repo-wide** (`README.zh.md` / `README_zh.md` are gone). The one exception is `layout/`, a self-contained sample project whose docs all pair as `*.en.md` + `*.zh.md` — do not "unify" it (2026-10-02).
- **Chinese README section titles are fully localized**: `## 使用方式`, `### API 列表` (no variants like "API 总览"; the English side is uniformly `### API`), `## 关键设计`, `## 许可证`; inline terms keep English (Apache License 2.0, API, identifiers); the license line is uniformly "Apache License 2.0，详见 [LICENSE](../../LICENSE)。". The English README keeps `## Usage` / `## License` (2026-08-23).
- **The EN and CN READMEs mirror section-for-section**, not just in punctuation.
- **Chinese body punctuation is full-width** (`，` `：` `（）` `。` `、` `——`); code blocks, inline code, links, and English terms are unchanged. Grep for `[一-鿿][,:;()]` must return zero. "The file was originally half-width" is to-be-fixed, not to-be-kept (2026-09-07).
- **A README carries no layering/marketing modifiers** ("belongs to the zero-dependency `stdlib` layer" / "Part of … stdlib layer") — only function / behavior / boundary. Genuine design reasons ("keeps this library zero-dependency") may stay; DESIGN docs may keep layering prose (2026-08-19).
- **In `cloud/**/README*.md`, reference identifiers with backticks** (`` `WrapClientExecutor` ``), not godoc-style `[WrapClientExecutor]` (in Markdown `[X]` is a literal bracket); the only exceptions are Markdown links `[label](url)` and anchors `](#...)`. Go source comments still use `[X]` (2026-10-01).
- **A stdlib package writes one merged README** (`README.md` EN + `README_CN.md`), in a fixed order: language switch line → positioning & scenarios (with a "what it is not" boundary) → Usage → Design → License; no `DESIGN` (2026-08-16). Other modules (`log` / `spring` / `cloud` / `starter` / `contrib`) keep the README + DESIGN four-file set — do not unify them.
- **Docs must not retain stale API signatures or references to non-existent fields / deleted types**; after an API change, sweep every `.md` repo-wide (`temp/` is the user's writing area — leave it).

## 7. Testing

- **Utility libraries first**: Prefer `stdlib/testing`'s `assert` (continue on failure) / `require` (abort on failure) assertions; don't pull in third-party libraries like testify. Default to `assert`, and use `require` only when a failure would cause subsequent code to panic or become meaningless (e.g. a nil check before dereferencing). Use the standard library `testing` directly only when you want to avoid extra dependencies.
- **Subtest grouping**: Use `t.Run()` to logically group different scenarios.
- **Table-driven tests**: For multi-input/output scenarios, the table-driven pattern is recommended; table-driven and subtests can be mixed — use whichever is more concise.
- **Boundaries of raw assertions**: Use `t.Error`/`t.Fatal` only where there's no corresponding assertion — e.g. timeout protection, `select` branches, or unrecoverable initialization failures.
- **Tests alongside production**: Test files live in the same package directory as production code; tests are living documentation.
- **Prove a contract with `TestXxx`**: assertions plus a comment naming the boundary are the default way to pin a contract. Do not open godoc `Example*` functions or `example_test.go` files for that purpose; runnable examples exist only when the example itself is the deliverable.
- **Every `X_test.go` must have a matching `X.go`** — no orphan test files without a main file. Shared test infrastructure (TestMain / OTel wiring / metric-assertion helpers) goes either in the test paired with the package's main file (e.g. `starter_test.go`) or in the test of its primary consumer — never in a standalone `observe_test.go` with no main file (2026-10-02).
- **Contract tests** (Spring Cloud Contract-style CDC: provider-side `Verify` + consumer-side `StubServer`) currently live in `cloud/experimental/contract/` (`cloud/contract/` does not exist yet — that is the target once a real consumer appears); a new protocol contract engine joins it as a sibling package. The HTTP engine stays zero-third-party-dependency (a deliberate choice, not a layer rule); do not propose moving it back to `stdlib` or to `contrib` (2026-08-16, 2026-09-10).
- Pure logic / configuration binding / assembly / command and argument encoding: use `go test` + test doubles (`httptest`, seam fake). miniredis is forbidden.
- The behavior of real backends (atomicity, expiry, concurrency, connection degradation, etc.) can only be answered by real services and must be verified. Until the test system for that layer is in place, it is covered uniformly by **example self-asserting smoke tests** (docker compose / real `REDIS_ADDR`; failures are shown as a non-zero exit code plus a success marker).
- Do not add `//go:build integration` test files; migrate existing ones to examples (parts that don't need a real backend become ordinary unit tests).
- A new starter that depends on an external service must ship an example smoke test, not only unit tests.
- All example smokes run through `scripts/check-examples.sh` (locally with a dir or glob, in CI one job per example). A smoke that could not run is not a pass: the entry point sets `SMOKE_REQUIRE_DOCKER=1`, so `smoke_require_docker` fails instead of skipping; only a machine without docker opts out with `SMOKE_REQUIRE_DOCKER=0`, and the summary then counts the skips apart from the passes.
- Long-term goal: build a behavior/load testing system for real backends; it will take over this layer, and examples will remain runnable examples only.

## 8. Go Idioms

- **Authentic Go**: Adapt Spring concepts without forcing object orientation; keep Go's natural idioms.
- **Use context correctly**: Request flows must carry `context.Context`; avoid casually using `context.TODO()`/`context.Background()`. Derive each new scope's context from the owner context above at the moment the scope begins — e.g. a server `Run` derives its loop ctx with `context.WithCancel(ctx)`, and each message derives its ctx from that loop ctx by adding trace/values — so cancellation, deadlines and log context flow down the ownership chain. Do not invent a root mid-flow; when an SDK callback passes a ctx that is not your lifecycle's, derive from the parent you own instead. When a genuinely orphan ctx root is needed (e.g. the root of a background stream), prefer starting it with `log.RootFields(...)` in non-test code — it doubles as the marker of a legitimate orphan-ctx start and attaches log fields in the same stroke; leave bare `context.Background()` to tests.
- **Boundary checks**: Validate input at API boundaries to catch errors early.
- **Avoid over-abstraction**: Abstract only when truly needed; follow YAGNI and don't pre-plan for an uncertain future.
- **Minimal dependencies**: Add only necessary external dependencies.
- **Subprocess IO**: When invoking external commands, wire stdout/stderr straight to `os.Stdout/Stderr` to keep output streaming; buffer only when you need to parse the output.
- **Generics**: When a generic helper's type parameter cannot be cleanly inferred, keep the parameter as `T` and convert explicitly at the call site — do not use `any` + a runtime `.(T)` assertion. Note that when `T` is inferred as an interface, passing a concrete value fails to compile (Go never implicitly satisfies an interface for a type argument); convert at the call site (`greet.GreetServiceHandler(&GreetProvider{})`) so the argument has the interface type — compile-time safe, no panic path. `any` + runtime assertion is reserved for cases where the call site genuinely cannot express the conversion. A generic guard function must be a free function (Go methods may not have type parameters).

## 9. Concurrency-Safe Design

- **Not concurrency-safe by default**: Unless explicitly designed for it, concurrency safety is not guaranteed; the caller decides whether to synchronize.
- **Declare explicitly**: If a type supports concurrent access, the documentation must say so.
- **Use synchronization primitives correctly**: `sync/atomic` for atomic flags, `sync.Mutex` to protect complex state, `channel` for communication.
- **Encapsulate concurrency details**: Hide complex synchronization logic behind a clean API.
- **A state transition function owns the change and its derived fields**: name it after the target state (`toOpenLocked()`), read `from := x.state` inside the function rather than taking it as an argument, and update the state and everything derived from it in the same function. Readers judge state only from the state field — never infer it from another field such as whether a timestamp is zero.

---

**Overall principle**: Clean, consistent craftsmanship. While preserving Go's natural idioms and performance, balance the familiar Spring programming model, and focus on developer experience through intuitive APIs and thorough documentation.
