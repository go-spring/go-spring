# Go-Spring :: Log

<div>
   <img src="https://img.shields.io/github/license/go-spring/log" alt="license"/>
   <img src="https://img.shields.io/github/go-mod/go-version/go-spring/log" alt="go-version"/>
   <img src="https://img.shields.io/github/v/release/go-spring/log?include_prereleases" alt="release"/>
   <a href="https://codecov.io/gh/go-spring/log" > 
      <img src="https://codecov.io/gh/go-spring/log/graph/badge.svg?token=QBCHVEK97Q" alt="test-coverage"/> 
   </a>
   <a href="https://deepwiki.com/go-spring/log"><img src="https://deepwiki.com/badge.svg" alt="Ask DeepWiki"></a>
</div>

[English](README.md) | [中文](README_CN.md)

> The project has been officially released, welcome to use!

**Go-Spring :: Log** is a high-performance and extensible structured logging library designed specifically for
the Go programming language. It provides a flexible tag-based classification system, contextual tracing-field
extraction, multi-level logging configuration, and multiple output options, making it ideal for a wide range of
server-side applications.

## Features

* **Multi-Level Logging**: Supports standard log levels such as `Trace`, `Debug`, `Info`, `Warn`, `Error`, `Panic`,
  and `Fatal`, suitable for debugging and monitoring in various scenarios.
* **Structured Logging**: Records logs in a structured key-value format, natively carrying tracing information
  such as `trace_id` and `user_id`, making them easy for log aggregation systems to parse and analyze.
* **Context Integration**: Extracts contextual tracing information (e.g., request ID, user ID) from
  `context.Context` and automatically attaches it to log entries.
* **Tag-Based Logging**: An innovative tag system distinguishes logs across different modules or business lines,
  with hierarchical suffix-wildcard matching, so a unified API is available without explicitly creating logger
  instances.
* **Plugin Architecture**:
    * **Appender**: Supports multiple output targets including console, plain file, and time-rolling file.
    * **Layout**: Provides both plain text and JSON formatting for log output.
    * **Logger**: Offers both synchronous and asynchronous loggers; asynchronous mode does not block the
      business thread.
* **Flexible Rolling Logs**: Rotates files automatically at fixed time intervals, cleans up expired logs, and
  can separate WARN-and-above logs into a dedicated file.
* **Performance Optimizations**: Utilizes buffer pools and log event object pools to minimize memory allocation
  overhead, with excellent benchmark results.
* **Dynamic Configuration Reload**: The logging configuration can be reloaded at runtime via `RefreshConfig`
  without restarting the application; reading configuration files is the caller's job.
* **Well-Tested**: All core modules are covered with unit tests to ensure stability and reliability.

## Core Concepts

### Tag

Tag is the core concept in this logging library, used to categorize logs. After a tag is registered via the
`RegisterTag` function, the configuration can group-match tags with a suffix wildcard (e.g. `_app_request_*`
matches all tags starting with `_app_request_`).

This design enables a unified logging API without explicitly creating logger instances; even third-party
libraries can emit logs in a standardized way. The framework automatically matches each tag to the most
specific logger.

Three prefixes are officially recommended, covering most backend scenarios:

| Prefix | Applicable scenarios | Example |
|--------|----------------------|---------|
| `_app_` | Application lifecycle and infrastructure (startup, configuration, connection pools, circuit breakers) | `_app_startup` |
| `_biz_` | Business processes and domain events | `_biz_order_create` |
| `_rpc_` | External dependency calls (databases, caches, MQ, downstream services) | `_rpc_redis_get` |

```go
// Register tags by category
var (
	TagAppStartup     = log.RegisterAppTag("startup", "init") // application startup phase
	TagBizOrderCreate = log.RegisterBizTag("order", "create") // order creation business
	TagRpcRedisQuery  = log.RegisterRPCTag("redis", "query")  // Redis query RPC
)
```

#### When to register a custom tag

Most users never care about log tags, and that is by design: an unconfigured tag falls back to the
default logger, which is the baseline behavior — not a degraded one. A tag is not a module identity;
it is a tuning handle. Register a custom tag only when you can answer the question
"who needs to adjust these logs independently of the main log?" Concretely:

1. **Default to `log.TagAppDef` / `log.TagBizDef`.** One-off assembly, lifecycle, and error logs —
   the vast majority of framework and starter logs — belong here. Do not register a tag just
   because "this is a module".
2. **Register a custom tag only for log populations that need independent tuning**: access logs
   (high volume, separately sampled or sinked), retry/circuit-breaker events, background relays,
   or logs bridged in from a third-party framework (use `RegisterRPCTag` to keep them contained).
   If you cannot name the operator who would tune it, use the default tag.
3. **A registered tag is a public configuration contract.** `logger.<tag>.*` becomes user-visible
   configuration and must be documented (e.g. in the starter README); a tag that is not documented
   should not exist.
4. **Framework code does not use `log.TagBizDef`.** Its fallback is `log.TagAppDef`; `TagBizDef` is
   the *business* fallback and belongs to applications.

Naming: `subType` is a short technology or product name (no `starter_` or family prefixes — the
`_app_` prefix already conveys that, and the 4-segment budget is scarce); the optional `action`
names a log population narrower than the module itself. An access log keeps `access` even when it
is the module's only population, because the kind is what an operator tunes. A module that registers
no tag — the default — logs assembly, lifecycle and one-off errors under `log.TagAppDef`; a
registered `("<name>", "")` tag is only for a module-wide population an operator tunes on its own
(background runner output, a debug trace behind its own switch), and it is documented like any other
config contract (2026-12-31).
When one family has a tag per backend, put the family in `subType` and the backend in `action` —
`("config", "apollo")`, `("discovery", "nacos")`, `("governance", "etcd")` — rather than joining
them into `subType` (`"discovery_nacos"`); both spell the same `_app_` tag, and the split keeps the
call shape uniform across families.

### Logger

A `Logger` is the component that actually processes logs. Different tags can be matched to different loggers,
and each logger can independently set its level and output. You can also retrieve a logger instance by name
via `GetLogger`, mainly for compatibility with legacy projects that record pre-formatted messages via `Write`.

### Log Levels

Seven levels are supported: `Trace`, `Debug`, `Info`, `Warn`, `Error`, `Panic`, and `Fatal`. Note that
`Panic` and `Fatal` are level semantics only (logs accompanying a panic / fatal error) - the library
does **not** panic or exit the process after recording; whether to terminate is the caller's decision.

A logger's `level` accepts two forms:

- Single level: `DEBUG`, meaning that level and above (e.g. `INFO` is equivalent to `INFO~FATAL`)
- Level range: `DEBUG~INFO`, emitting only logs inside the range - useful for filters like
  "everything below WARN"

When no logger is configured, the default level is `INFO` (overridable via the `GS_LOGGER_DEFAULT_LEVEL`
environment variable).

### Caller Information

Every log entry automatically carries the caller's file name and line number. The default `fast` mode
(caches per call-site PC; identical results to `default` but faster) can be adjusted via the
`GS_LOGGER_CALLER_TYPE` environment variable:

| Value | Description |
|-------|-------------|
| `fast` | Default. Caches lookups by call-site PC; output is identical to `default`, just faster |
| `default` | Resolves through `runtime.Caller` on every call, no caching |
| `none` | No caller information collected, best performance |

### Contextual Field Extraction

You can configure hook functions to extract contextual data from `context.Context` and include it in log entries:

* `StringFromContext`: extracts a string value from the context (e.g., a request ID), shown as a
  standalone segment
* `FieldsFromContext`: returns a list of structured fields from the context, such as trace ID or user ID

Both hooks are package-level function variables set once at process startup (`starter-otel` sets them
automatically to emit tracing fields). Extracted fields are placed before business fields. Both are
invoked for every log entry - keep them lightweight and prefer cached values.

#### Attaching fields from within a call

The hooks above are process-wide and single-slot. For per-request fields, put them on the context:

```go
// Applies to everything logged below this point, framework-emitted lines
// included.
ctx = log.WithFields(ctx, log.String("user", u), log.String("tenant", t))
```

`WithFields` flows downward: a deeper frame that adds a field cannot be seen by the frame above it.
`log.RootFields(...)` mints the other end of the chain: a fresh root carrying exactly the given
fields, for a frame that *starts* a path (a background worker, a watch trigger) rather than
extending one. Nothing upstream is inherited, so fields cannot accumulate across calls.

```go
ctx := log.RootFields(log.String("trace_id", id), log.String("data_id", d))
```

For a single summary line printed at the end of a request - the wide-event shape, where handlers
accumulate as they go and one line carries the result - use a `Collector`, which is shared and
mutable:

```go
// At the entry point:
ctx, col := log.NewCollector(ctx)
// Anywhere below, including business code:
log.Collect(ctx, log.String("order_id", id))
// At the end of the request:
log.Info(ctx, tag, col.Fields()...)
```

Every log event printed with such a context picks both channels up automatically - no call site has
to opt in, which is why framework-emitted lines carry them too. Fields are snapshotted when added,
and live exactly as long as the context does; there is no cleanup to call. On a duplicate key the
later source wins, in this order: `WithFields` chain → `Collector` → `FieldsFromContext`.

`log.CarriedFields(ctx)` reads the `WithFields` chain back out, for a frame that cannot derive from
the source context and must carry its fields onto another one:

```go
// Re-root a request's fields onto a long-lived context.
ctx = log.WithFields(appCtx, log.CarriedFields(reqCtx)...)
```

It returns the chain only: a `Collector`'s fields are bound to the request that installed it and do
not travel with the call.

#### Trace identity lives as long as its context

A unit of background work - one job run, one watch-triggered refresh, one resolve or weight update -
is a *path*. Every path carries a `trace_id` from the context it starts on, so all of its lines,
framework-emitted ones included, group back into one story.

A unit inherits exactly two things from a parent context: **cancellation** and **fields**. That is
the whole judgement, and it decides which constructor to reach for:

- **Want cancellation? Derive** - `log.WithFields(parent, ...)` on a new variable, minting the id
  there. Derive only from the unit's *supervisor*, because the parent link is what makes the
  supervisor's stop reach the unit (a scheduler cancelling an in-flight run).
- **Want only identity? Start a root** - `log.RootFields(...)`, re-attaching whatever fields the
  unit needs. Never derive from a long-lived context merely to inherit its fields: that chains the
  unit onto a scope which outlives it, the opposite of bounded. `RootFields` is a *boundary*, not
  the fallback for a frame that happens to have no context at hand.

The identity's scope is the context's lifetime, and the rest follows from it:

- **Mint at the head of a bounded path.** One run of a scheduled job gets one id; a job that fires a
  thousand times gets a thousand. An id earns its place by spanning a round worth *disambiguating*:
  several interleaved or concurrent rounds, or a round whose lines a consumer continues. A lone
  diagnostic line needs none - and neither does a startup phase's debug trail, which is sequential
  and unambiguous even when it is long: an id there is noise that looks like correlation. And where
  a real context is already in scope, log with it instead of reaching for `context.Background()`.
- **Never mint on a context that outlives the path.** An application root, a scheduler's root, a
  long-lived loop's context (a discovery watcher, a client's cached context) all outlive any single
  round, so an id there covers thousands of unrelated rounds - a trace leak. Those contexts carry
  only the fields constant for the object they describe.
- **A generation is not a path.** Bounded but potentially very long units - a leadership term, a
  watch's reconnect generation - get no id: one id over hours of unrelated activity correlates
  nothing.
- **Derive, never write back.** Never assign a per-round context into a shared or long-lived
  variable, and never store a path context on a struct or hand it to a goroutine that outlives the
  round.
- **Where a span exists, do not mint.** A cross-process path already carries a real `trace_id` from
  its span; a hand-minted one would put a second value under the same key. Re-attach the path's
  constant fields onto the span's context instead. A unit that opens a span of its own is in the
  same position - and when no tracer is installed, that span yields no identity at all, so the unit
  falls back to naming itself.

This package carries the id but does not invent it: the caller mints it, with
[`randutil.Hex(16)`](../stdlib/randutil/README.md) giving 32 hex characters - the width of an OTel
TraceID. An empty `RootFields()` is `context.Background()`: a plain starting point, no fields and no
identity.

## Logging API

Every level takes a required `msg` string followed by fields. The message must be a **constant
string without formatting verbs** — variable data goes into structured fields, never into the
message. Note that the field parameter takes two different forms:

- `Trace` / `Debug` take an **optional lazy builder** `func() []Field` (variadic: omit it, or
  pass `nil`, when the call has no fields to add; only the first one is used) - the closure is not
  invoked (and nothing is allocated) when the level is disabled; ideal for high-frequency debug logs
- `Info` through `Fatal` take **ready-made fields** `...Field` - fields are constructed before
  the call

```go
log.Debug(ctx, tag, "login succeeded", func() []log.Field {
	return []log.Field{log.String("user_id", "10001")} // skipped when level disabled
})
log.Info(ctx, tag, "user logged in", log.String("user_id", "10001"))
```

`Error` carries its error as a dedicated argument:
`log.Error(ctx, tag, err, "handle order request failed", log.String("k", v))`. Every other level
takes the error as the `log.Err(err)` field. For the rare case that genuinely needs a formatted
message (relaying user input, bridging an external framework), use `log.Record` with
`log.Msgf(...)` — it is the escape hatch for custom situations, not the default.

Common field constructors:

| Category | Functions |
|----------|-----------|
| Message | `Msg` / `Msgf` |
| Scalars | `Nil` / `Bool` / `Int` / `Uint` / `Float` / `String` (each with a nullable `XxxPtr` variant) |
| Error | `Err` (records the error message under the fixed `error` key; nil records null) |
| Slices | `Bools` / `Ints` / `Uints` / `Floats` / `Strings` |
| Composite | `Reflect` (encode any value via reflection) / `Any` / `Array` / `Object` (nested fields) / `FieldsFromMap` |

### Writing the message

A message records a constant event description - the module or the acting subject; every variable
value (a key, a path, an id, a backoff, a count, a duration) goes into a structured field, never
spliced into the text: sampling identifies repeated lines by their message text, and an
interpolated value makes every occurrence look new, defeating it. The API enforces this — the
`msg` parameter is a plain string, and `Msgf` stays legitimate only where the content is
inherently dynamic (relaying user input, echoing a peer's raw reply, or bridging an arbitrary
value from an external framework) via `log.Record`. Structured logging is not an excuse to drop
the human words: still write `log.Warn(ctx, tag, "load config failed", fields...)` with a message
a human can read.

Wording follows the event's time-tense, and each tense keeps one shape:

| Tense | Shape | Example |
|-------|-------|---------|
| about to act | verb, imperative | `start ...` |
| acting now | progressive | `creating rocketmq client`, `loading nacos config` |
| done, an action result | verb + `success` | `load vault config success` |
| done, a state change | the state sentence itself | `election: became leader`, `nats connection closed` |
| failed | verb phrase + `failed` | `create apollo client failed` |
| skipped | `skip` prefix | `skip ...` |

`success` and `failed` must pair greppably, and the verb must match the module's own failure
message (`create ... failed` pairs with `create ... success`, not a mechanical `init`).
Connection/recovery and terminal events (`mqtt connected`, `watch recovered`, `client closed`,
`server stopped`) never take `success`. The progressive form is explicitly accepted - do not
flatten every line to the imperative. (2026-10-04)

Finally, do not wrap the logger to save a few lines: `log.Warn` hard-codes the caller skip to 2,
so a wrapper makes every call site report the wrapper's own line. Either inline `log.X`, or call
`log.Record(ctx, level, tag, skip, ...)` and compute the skip yourself.

### Field conventions

- **Align field keys with the observability vocabulary.** A key should match the metric attribute
  / span attribute of the same name, so a log joins to its metric and its trace by field. When one
  operation emits both a metric and a log, both share one set of keys (`system` / `service` /
  `operation` / `status`); define those keys in one place, not once at every site - a drifted key
  is a silently broken join. Where the two sides' prefixes disagree, follow the metric and do not
  invent a third name. (2026-09-16, 2026-10-04)
- **Attach scope-constant fields to the context.** A field that holds for a whole scope is mounted
  once, with `ctx = log.WithFields(ctx, ...)`, at the scope boundary (a config starter's `Load`, an
  election's `serveTerm`, a discovery watcher's `watchInformer`), instead of being re-spliced into
  every line. Two contexts in one function get separate names (`ctx` for this call, `wctx` for the
  goroutine's life), and one group of fields uses one helper. A function with no context mints one
  once at the top (`ctx := context.Background()`) and says where the chain starts - not a fresh
  `Background()` in every helper. (2026-10-04)
- **Log with the operation's own context.** A cancelled context still carries the path's identity;
  swapping in `context.Background()` drops the correlation. Only a background loop that genuinely
  has no context starts from `Background`.

### Choosing a level

A key action node - a state change, a lifecycle event, a cross-boundary action - must log; only
the level differs, and the level carries the consequence while the fields carry the dimensions:

- high-frequency success → `Debug` (off by default)
- normal, low-frequency flow → `Info`
- self-healing or degraded, no operator needed → `Warn`
- needs a human → `Error`

Dropping the `Debug` lines drops the scene an investigation needs - keep them. (2026-09-24)

### Errors in logs

- Production code never passes nil to `log.Error`, tests included: a warning about a state or a
  lifecycle edge must still be a real error, built with `errutil.Explain(nil, "<context>")`; a nil
  guard is only a fallback for third-party input. Printing an error log without giving the reason
  is worthless. (2026-10-04)
- `log.Any("error", err)` migrates to `log.Err(err)`; write new code with `Err`.

## Output Formats

**TextLayout** (default, plain text with `||` separators):

```
[INFO][2026-08-19T10:23:45.123][main.go:42] _app_def||event=user_login||user_id=10001||msg=user logged in successfully
```

**JSONLayout** (friendly to log aggregation systems):

```json
{"level":"info","time":"2026-08-19T10:23:45.123","fileLine":"main.go:42","tag":"_app_def","event":"user_login","user_id":10001,"msg":"user logged in successfully"}
```

Contextual fields (produced by `StringFromContext` / `FieldsFromContext`) precede business fields in
both formats.

## slog integration

`SlogHandler` makes this package the backend for Go's standard `log/slog`
track, so third-party libraries that log through slog join the same tag
routing, level configuration, layout and context fields (trace_id) as the
framework's own lines:

```go
// Register the tag during init (before the logging config refreshes).
var tagSlog = log.RegisterAppTag("slog", "")

func main() {
    slog.SetDefault(slog.New(log.SlogHandler(tagSlog)))
    // ...
}
```

- Records are routed to the handler's tag. Filtering stays with that tag's
  configured logger, so one log config governs both sources.
- Levels map by slog's offsets: `< Debug` → TRACE, `< Info` → DEBUG,
  `< Warn` → INFO, `< Error` → WARN, otherwise ERROR.
- Attrs map to typed fields. Groups flatten with `.` (`http.method`); an
  `error` attr becomes `log.Err`; duration/time render as `5s` / RFC 3339.
- The caller comes from the record's pc; context fields (trace_id) are injected
  exactly as for framework logs.
- Options: `SlogLevel(func(slog.Level) Level)` overrides the mapping,
  `SlogGroupSeparator(sep)` changes the group separator.

The adapter only converts and forwards; it never re-implements filtering or
formatting, so there is no second place to configure.

## Third-party adapters

Libraries with their own logging interfaces reach this pipeline through a
separate adapter module, so the core package depends only on the standard
library. Each module converts that library's records into gs fields and hands
them to `Record` (or `RecordAt` when the source supplies file/line);
filtering and formatting stay with the tag's configured logger, so one log
config governs every source.

| Library | Module | Entry point |
|---|---|---|
| `log/slog` (standard library) | this package | `SlogHandler(tag)` |
| [logr](../log/adapters/logr) | `go-spring.org/log/adapters/logr` | `logradapter.Logger(tag)` |
| [zap](../log/adapters/zap) | `go-spring.org/log/adapters/zap` | `zapadapter.Core(tag)` |
| [zerolog](../log/adapters/zerolog) | `go-spring.org/log/adapters/zerolog` | `zerologadapter.Writer(tag)` |
| [logrus](../log/adapters/logrus) | `go-spring.org/log/adapters/logrus` | `logrusadapter.Hook(tag)` |
| [grpclog](../log/adapters/grpclog) | `go-spring.org/log/adapters/grpclog` | `grpclogadapter.New(tag)` |
| [hclog](../log/adapters/hclog) | `go-spring.org/log/adapters/hclog` | `hclogadapter.Logger(tag)` |

Context is inherited only where the source library has it: slog records carry
a context and logrus entries expose `Entry.Context`; logr, zap, grpclog,
hclog and zerolog calls carry none — so trace_id is not injected for them.

## Installation

```bash
go get go-spring.org/log
```

## Quick Start

```go
package main

import (
	"context"
	"encoding/json"
	"os"

	"go-spring.org/log"
	"go-spring.org/stdlib/flatten"
)

func main() {
	// Configure context field extraction.
	// You may also use StringFromContext if only strings are needed.
	log.FieldsFromContext = func(ctx context.Context) []log.Field {
		return []log.Field{
			log.String("trace_id", "0a882193682db71edd48044db54cae88"),
			log.String("span_id", "50ef0724418c0a66"),
		}
	}

	// Load the logging configuration from a file. Parsing the file is the
	// caller's job: decode it into a map, flatten it, then refresh.
	b, err := os.ReadFile("log.json")
	if err != nil {
		panic(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		panic(err)
	}
	if err := log.RefreshConfig(flatten.Flatten(m)); err != nil {
		panic(err)
	}

	ctx := context.Background()

	// Structured logging: constant message + fields
	log.Info(ctx, log.TagAppDef, "app started",
		log.String("version", "v1.0.0"),
	)
	log.Error(ctx, log.TagBizDef, err, "handle order request failed")
}
```

## Configuration

Go-Spring :: Log supports property files, JSON, YAML, and other configuration formats — the caller parses the
file into a flat property map (e.g., via `stdlib/flatten`) and hands it to `RefreshConfig`. For example:

```properties
# Async logger buffer size
bufferSize=1000

# File appender
appender.file.type=FileAppender
appender.file.dir=./logs
appender.file.file=app.log
appender.file.layout.type=JSONLayout

# Console appender
appender.console.type=ConsoleAppender
appender.console.layout.type=TextLayout

# Root logger
logger.root.type=Logger
logger.root.level=INFO
logger.root.appenderRef.ref=console

# Dedicated async logger for matching tags
logger.request.type=AsyncLogger
logger.request.level=DEBUG
logger.request.tag=_app_request_*,_rpc_*
logger.request.bufferSize=${bufferSize}
logger.request.onBufferFull=block
logger.request.appenderRef[0].ref=file
```

**Configuration notes**:
- `appender.xxx.type` - appender type
- `logger.yyy.type` - logger type
- `logger.yyy.level` - log level range, supports forms like `DEBUG` and `DEBUG~INFO`
- `logger.yyy.tag` - list of tags to match, supports the suffix wildcard
- `logger.yyy.appenderRef[n].ref` - name of a linked appender; multiple refs allowed
- `logger.yyy.appenderRef[n].level` - optional per-appender level filter
- `${property}` variable references are supported

### Inline Configuration Expressions

`RefreshConfig` also accepts an inline construction shorthand: a key ending in `!` has its value parsed as a `Type { field = value }` expression and flattened under that key (the `!` is stripped). It is shorthand for the `type` entry plus dotted keys:

```go
err := log.RefreshConfig(map[string]string{
	"appender.console!":           "ConsoleAppender { layout = TextLayout {} }",
	"logger.root.type":            "Logger",
	"logger.root.level":           "INFO",
	"logger.root.appenderRef.ref": "console",
})
// appender.console! expands to:
//   appender.console.type        = ConsoleAppender
//   appender.console.layout.type = TextLayout
```

- Only `log.RefreshConfig` expands `!` keys; `log.Refresh` and the application framework (`spring/gs` configuration) take already-flat keys.
- Values may be quoted strings, identifiers, numbers, or nested `Type { ... }` expressions; duplicate expanded keys are rejected.
- The same syntax works after flattening a JSON/YAML/properties file whose key ends in `!`.

### Common Settings

Frequently used attributes of each plugin beyond `type` (unlisted ones use defaults):

**FileAppender / RollingFileAppender**

| Attribute | Default | Description |
|-----------|---------|-------------|
| `dir` | `./logs` | Log directory |
| `file` | - | Log file name (required) |
| `layout` | `TextLayout` | Layout plugin |
| `interval` | `1h` | Rotation interval (Rolling only, e.g. `24h`) |
| `maxAge` | `168h` | Max retention of old logs; expired files are cleaned automatically (Rolling only) |
| `syncLock` | `false` | Recommended when multiple goroutines write the same file (Rolling only) |

**Logger (SyncLogger / AsyncLogger)**

| Attribute | Default | Description |
|-----------|---------|-------------|
| `level` | all | Log level range |
| `tag` | - | List of tags to match (required for every logger except root) |
| `bufferSize` | `10000` | Buffered event count for async mode, minimum 100 (Async only) |
| `onBufferFull` | `discard` | Buffer-full strategy: `block` / `discard` / `drop-oldest` (Async only) |

**TextLayout / JSONLayout**

| Attribute | Default | Description |
|-----------|---------|-------------|
| `fileLineMaxLength` | `48` | Max display width of the caller's "file:line" field; longer values are truncated |

Convenience loggers (`ConsoleLogger`, `FileLogger`, `RollingFileLogger`) build their appenders in-tree -
configure `dir` / `file` / `layout` and other same-named fields directly on the logger. `RollingFileLogger`
additionally supports `separate` (WARN-and-above go to a `.wf` file) and `async` + `bufferSize` +
`onBufferFull` (built-in async output).

## Built-in Plugins

### Appender

| Plugin | Description |
|--------|-------------|
| `ConsoleAppender` | Writes to standard output |
| `FileAppender` | Writes to a single file |
| `RollingFileAppender` | Rotates files at fixed time intervals, automatically cleans up expired logs |
| `DiscardAppender` | Discards all logs |

### Layout

| Plugin | Description |
|--------|-------------|
| `TextLayout` | Human-readable plain text format |
| `JSONLayout` | Structured JSON format |

### Logger

| Plugin | Description |
|--------|-------------|
| `Logger` / `SyncLogger` | Synchronous logger that writes on the calling thread |
| `AsyncLogger` | Asynchronous logger processed by a background thread without blocking the business logic. Supports three buffer-full strategies: `block` (wait for space), `discard` (drop the new event), `drop-oldest` (drop the oldest event) |
| `ConsoleLogger` | Convenience logger that writes directly to the console |
| `FileLogger` | Convenience logger that writes directly to a file |
| `RollingFileLogger` | Convenience logger for time-rolling files, supports error-log separation |
| `DiscardLogger` | Discards all logs |

**RollingFileLogger features**:
- Rotates log files automatically at the configured time interval
- Automatically removes old logs beyond the maximum retention period
- Supports `separate=true` to split WARN-and-above logs into a dedicated `.wf` file, making troubleshooting easier

## Benchmarks

The project ships benchmarks against mainstream logging libraries (zap, logrus, zerolog, slog, etc.); this
library delivers excellent performance while keeping a concise and extensible API. Run the following command
to see the comparison:

```bash
go test -bench=. ./benchmarks/logs
```

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `GS_LOGGER_DEFAULT_LEVEL` | `INFO` | Default level when no logger is configured; accepts level-range syntax |
| `GS_LOGGER_BUFFER_CAP` | `10KB` | Pool-return cap for encoding buffers; larger buffers are discarded |
| `GS_LOGGER_CALLER_TYPE` | `fast` | Caller-info mode: `fast` / `default` / `none` |

Environment variables are read at process startup and do not take effect if changed at runtime;
use `RefreshConfig` for runtime adjustments to the logging topology.

## Custom Extensions

You can customize output targets and formats by implementing the `Appender` / `Layout` interfaces:

```go
type KafkaAppender struct {
	log.AppenderBase // built-in Name / Layout common fields

	Topic string `PluginAttribute:"topic"`
	// ... your Kafka producer
}

func (c *KafkaAppender) Start() error         { return producer.Connect() }
func (c *KafkaAppender) Stop()                { producer.Close() }
func (c *KafkaAppender) ConcurrentSafe() bool { return true }
func (c *KafkaAppender) Append(e *log.Event) {
	// encode the event with c.Layout and send it; do not hold the Event past Append
}

// Register during package init; then use appender.kafka.type=KafkaAppender in config
func init() {
	log.RegisterPlugin[KafkaAppender]("KafkaAppender")
}
```

Two things to note:

- An appender whose `ConcurrentSafe` returns `false` can only be attached to an `AsyncLogger`
  (written serially by the background thread); concurrency-safe appenders also work with
  synchronous loggers
- `Append` must not modify or retain the `Event` - it is a pooled object that may be reused at
  any time

### Writing a third-party log adapter

An adapter that brings another logging library into this pipeline has two seams:

- `Tag.Enabled(level)` answers the source library's own enabled/verbosity check without
  building any fields;
- `RecordAt(ctx, level, tag, file, line, fields...)` emits a record when the source library
  has already resolved the caller (zap/logrus `Entry.Caller`, zerolog's `caller` field). When
  the caller must be derived from the stack, use `Record(ctx, level, tag, skip, fields...)`
  and pass the frame count instead.

## Architecture & Design

This library is Go-Spring's foundation logging library with zero business dependencies (only
`stdlib` and the Go standard library); it is consumed by `spring/` and every `starter-*`.
Design goals: **pluggable, config-driven, zero allocation per event on the hot path**.

### Layered Model

A log entry flows through three layers from call site to disk:

```
caller                    config (RefreshConfig)               output
log.Info(ctx, tag, ...) -> Tag -> Logger -> Layout -> Appender
```

- **Tag**: the sole caller-side entry point. Business code holds a `*Tag` and never a `Logger`
  value, so a config refresh can atomically rebind loggers without callers noticing.
- **Logger**: matched by tag, each with its own level and output.
- **Layout / Appender**: formatting and output targets, registered via `RegisterPlugin`;
  config values like `type=JSONLayout` are resolved through this registry.

### Hot Reload

`RefreshConfig` takes a flat property map, then atomically swaps the global logger/appender
set behind atomic pointers: readers take no locks and no logs are lost during the swap.
`Refresh` also starts new plugins and stops the replaced ones (implement `Lifecycle` to
participate). Reading and parsing the configuration file is the caller's job - the library
does not bind itself to any config format.

### Performance Design

- **Zero-allocation field construction**: the primary API takes a `func() []Field` builder, so
  level-disabled call sites allocate nothing for fields; there are no formatted variants — the
  message is always a constant string and variable data always goes into fields.
- **Object pooling**: log events and encoding buffers come from `sync.Pool`; buffers larger
  than 10 KB are discarded instead of returned to the pool (tunable via the
  `GS_LOGGER_BUFFER_CAP` environment variable).
- **Value-type fields**: `Field` is a value type; primitive helpers like `Bool`/`Int`/
  `String`/`Msg` build fields without allocating a slice.

### Usage Constraints

- Tags can only be declared during package init: calling `RegisterTag` after the first
  `RefreshConfig` panics - this is part of the atomic-swap contract.
- Tag naming rules: 3–36 characters, lowercase letters / digits / underscores only, 1–4
  segments; `RegisterAppTag` / `RegisterBizTag` / `RegisterRPCTag` generate well-formed names
  automatically.
- In a custom `Appender`, do not retain a `Field.Any` slice or a `*bytes.Buffer` past
  `EncodeTo` - they are pooled objects that may be reused at any time.
- Only console / file / rolling-file sinks ship in-tree. Remote outputs such as Kafka or Loki
  belong in their own starter implementing and registering an `Appender`, keeping this library
  dependency-free.

## License

Go-Spring :: Log is licensed under the [Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0).
