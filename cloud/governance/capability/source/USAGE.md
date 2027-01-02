# source — Usage

[English](USAGE.md) | [中文](USAGE_CN.md)

`cloud/governance/capability/source` carries a governance document from wherever it is stored to the control-plane root that applies it. The package knows how a document arrives, and it does not know what the document means. A root such as `timeoutretry` or `fault` declares the document's type, and this package reads, parses, watches and delivers that type.

## 1. What is in the package

| Name | Kind | What it does |
| --- | --- | --- |
| `Source[T]` | interface | Holds the latest committed document of type `T` and delivers each new one to one subscriber. |
| `Snapshot[T]` | struct | One version of the document: the value, its version and where it came from. |
| `PushSource[T]` | struct | A ready-made `Source[T]` with one snapshot and one subscriber. |
| `FileSource[T]` | struct | A `Source[T]` that watches one file and reloads it when the file changes. |
| `FileConfig` | struct | The bindable settings of a file source, with the single field `Path`. |
| `Parse[T]` | function | Parses bytes in one of the config formats and binds them into a `T`. |
| `ContentVersion` | function | Derives a short version string from the document's bytes. |
| `Root[T]`, `Arm` | struct, function | The consumer side: a root applies each snapshot and records the outcome. |
| `Report`, `State`, `Reporter` | struct, type, interface | The convergence state of one root, as the actuator serves it. |

The package imports no document type. `T` is always supplied by the caller, and the document types live in the control-plane and data-plane packages.

## 2. Parsing a document

```go
func Parse[T any](name string, data []byte, format string) (T, error)
```

`Parse` runs the bytes through the same readers that application configuration uses, flattens the result, and binds it into a `T` with `conf.Bind`.

The name is the document's identity, such as a path or a config-center key. It has two uses. It labels errors, and when `format` is empty it picks the reader by the file extension. A name without an extension is read as properties. An explicit `format` overrides the extension, and it can be written as a name such as `yaml` or as an extension such as `.yaml`.

| Extension | Reader |
| --- | --- |
| `.json` | JSON |
| `.properties`, `.props` | Java properties |
| `.yaml`, `.yml` | YAML |
| `.toml`, `.tml` | TOML |

`T` declares its own key space. Every top-level field of `T` carries a full key on its `value` tag, and the fields below it stay relative to their parent. The two document shapes in the repository show the range. `resilience.TimeoutRetrySettings` has one field tagged `${services:=}`, so its file starts with `services[0].service=...`. `fault.Document` has fields tagged `${spring.fault.run-id}`, `${spring.fault.client:=}` and `${spring.fault.server:=}`, so its file starts with `spring.fault.`.

Binding follows the rules of `conf.Bind`:

- A key that `T` does not name is ignored.
- A document that carries none of the keys `T` names binds the zero value of `T`, and that is not an error.
- A tag without a default fails the bind when its key is missing.
- Each field's `expr` tag is evaluated, and a failing one fails the bind.
- When `T` has a `Validate() error` method, then `conf.Bind` calls it after all fields are bound.

There is no check that the document belongs to this root. An emptied section and a deliberate empty document read the same, so a document that must never be empty says so in its own binding. `fault.Document` does this with its required `spring.fault.run-id`.

`Parse` returns three errors of its own. A format with no registered reader gives `unsupported config format "<format>"`. Bytes the reader cannot parse give `source <name>: parse failed`. A bind failure gives `source <name>: bind failed`, and the bind's own message follows it.

`gs/gs-console` validates the documents it publishes with this same function, so the console accepts what a source would accept.

## 3. The `Source` contract

```go
type Source[T any] interface {
    Snapshot() Snapshot[T]
    Subscribe(cb func(ctx context.Context, snapshot Snapshot[T]))
}
```

`Snapshot` returns the latest committed document as an in-memory read. It never fetches, because a root calls it while it starts, and a blocking read there would stall startup.

```go
type Snapshot[T any] struct {
    Value   T      // the committed document
    Version string // the source's version of Value
    Source  string // where the document came from, such as "etcd:/app/governance.yaml"
}
```

`Version` is opaque to the root. The root shows it in reports and uses it to skip a version it has already applied, and a source gives a changed document a changed version. `Source` is set by the implementation. The values in the repository are `default`, `file:<path>`, `etcd:<key>`, `consul:<key>`, `nacos:<group>/<dataId>` and `k8s:<namespace>/<name>#<key>`.

`Subscribe` registers the one consumer of the source. A second call replaces the first callback.

A source keeps these promises:

- The first read is part of construction. When the constructor returns, `Snapshot` already holds the latest committed document. A source that cannot read its document fails its constructor, and the process fails to start.
- A zero `Value` means an empty document that the source actually read. It never means "not loaded yet".
- Deliveries are serialized. The callback never runs concurrently with itself.
- Deliveries move forward. A source never delivers content older than what it already delivered.
- The callback never sees a document that failed to parse or bind. On a bad document the source keeps the last good snapshot and logs.
- The callback has no error return. A failure inside the callback goes to the log and does not travel back to the source.

The context handed to the callback belongs to the change. A source puts the change's coordinates on it, and `FileSource` adds a `trace_id`, so that the root logs what it did under the same identity. A source with nothing to say about a delivery passes `log.RootFields`.

The interface has no `Close`. A source that owns resources exports its own `Close() error`, and the bean that registers the source passes that method to `Destroy`.

## 4. `PushSource`

```go
func NewPushSource[T any](initial T, source ...string) *PushSource[T]
func (s *PushSource[T]) Push(ctx context.Context, snapshot Snapshot[T])
```

`NewPushSource` returns a source that already holds `initial`. The initial value is a committed document. A zero value says "start on an empty document". The optional name fills `Snapshot.Source`.

`Push` adopts a snapshot as the latest one. When a callback is registered, then `Push` also delivers the snapshot to it with the given context. Before any `Subscribe`, a push only moves the snapshot, and the root picks the snapshot up when it arms itself. A pushed snapshot with an empty `Source` takes the source's own name.

`PushSource` has no locking. `Subscribe` must complete before the first concurrent `Push`, and that order is what the container gives, because a root subscribes during wiring and a source's delivery loop starts after wiring.

An adapter embeds `PushSource` to become a `Source`, and the embedding promotes `Push` as well. `Push` skips the adapter's parse and deduplication, so callers of an adapter must not call `Push` on it.

## 5. `FileSource`

```go
func NewFileSource[T any](ctx context.Context, path string) (*FileSource[T], error)
func (s *FileSource[T]) Run(ctx context.Context) error
func (s *FileSource[T]) Close() error
```

`NewFileSource` reads and parses the file once and returns a source that holds the result. The snapshot's `Source` is `file:<path>` and its `Version` is `ContentVersion` of the file's bytes. A file that cannot be read gives `file source: read <path> failed`, and a file that cannot be parsed gives the error described in section 2. Both fail the constructor.

`Run` is the `gs.Runner` hook, and the container calls it after every bean is wired. It starts a watcher and returns at once. The watcher watches the directory that holds the file, not the file itself, so an update that replaces the file by rename is still seen. Every event in that directory triggers a reload. `Run` returns an error when the watcher cannot be created or the directory cannot be added to it. When no root has subscribed yet, then `Run` logs a warning with the path and still starts the watcher.

A reload reads and parses the file again:

- The read or the parse fails: the source logs an error and keeps the last good snapshot. Nothing is pushed.
- The file's content is unchanged: nothing is pushed. A touch without an edit changes no version.
- The content changed: the source pushes the new document. The push carries a fresh `trace_id` and the `path` field.

Errors reported by the watcher itself are not logged. When the watcher's channels close, the loop ends.

`Close` stops the watcher and waits for the reload loop to return, so a closed source can no longer push. You can call `Close` on a source that was never run, and you can call it more than once. It returns the watcher's own close error.

`FileConfig` is the bindable form of a file source's settings:

```go
type FileConfig struct {
    Path string `value:"${path}"`
}
```

The key is `path` under whatever prefix the binder passes. Nothing in this repository binds `FileConfig` today. The file sources in the examples pass the path to `NewFileSource` as a plain argument.

## 6. `Root` and `Arm`

```go
func Arm[T any](ctx context.Context, name string, src Source[T],
    apply func(ctx context.Context, doc T) error) (*Root[T], error)

func (r *Root[T]) Refresh(ctx context.Context, doc T) error
func (r *Root[T]) Status() Report
```

`Arm` is how a root consumes a source, and it does three things in order. It applies the source's current snapshot. It subscribes to the source. It returns the root.

The first apply runs during wiring. When it fails, then `Arm` returns the error and the process fails to start. A later push has nobody who could react, so a failed apply is logged and recorded in the report, and the previous document keeps serving.

Each pushed snapshot goes through the same `apply`. A snapshot whose version equals the applied version is skipped. On success the root logs `<name>: config applied`. On failure it logs `<name>: config apply failed` with the error.

`Refresh` pushes one document into the data plane without going through a source, and it returns the apply error. `Refresh` does not change the report.

A root is not safe for concurrent use. Its source delivers one change at a time, and the initial load happens during wiring.

## 7. Who provides a source

A root never registers a transport of its own. Each control-plane root package registers two beans in its `init`:

- A default source, which is `NewPushSource` over the zero document with the name `default`. The bean is conditional on no other `Source[T]` being present, so a process with no transport starts with an empty document.
- The center, which is a `Root[T]`. Its constructor takes the data-plane authority and the source, calls `Arm`, and is exported as `gs.Rooter` and as `source.Reporter`.

| Root | Document type | Default source bean | Center bean |
| --- | --- | --- | --- |
| `loadbalance` | `loadbalance.Settings` | `selection.source` | `selectionCenter` |
| `timeoutretry` | `resilience.TimeoutRetrySettings` | `limits.source` | `limitsCenter` |
| `ratelimit` | `resilience.RateLimitSettings` | `rateLimit.source` | `rateLimitCenter` |
| `circuitbreaker` | `resilience.BreakerSettings` | `breaker.source` | `breakerCenter` |
| `admission` | `admission.Settings` | `admission.source` | `admissionCenter` |
| `fault` | `fault.Document` | `fault.source` | `faultCenter` |

Exactly one `Source[T]` may exist for a root. Two beans of the same type make the injection ambiguous, and the container rejects it.

A root exists in a process only when the root's package is imported. The governance starters import all six so that the sources they register have consumers.

Three kinds of code register a real source:

- `starter-governance-consul`, `starter-governance-etcd`, `starter-governance-k8s` and `starter-governance-nacos` register one remote source per configured root. `spring.governance.source.backend` selects the starter, and each starter's README lists its own keys. These sources embed `PushSource`, run as `gs.Runner`, and share one client per process.
- The governance examples register `FileSource` beans. The next snippet is the wiring.
- Any other pusher, such as a console stream, can build a `PushSource` and call `Push`.

```go
gs.Provide(func(ctx context.Context) (*source.FileSource[resilience.TimeoutRetrySettings], error) {
    return source.NewFileSource[resilience.TimeoutRetrySettings](ctx, "conf/timeoutretry.properties")
}, gs.IndexArg(0, gs.ContextArg())).
    Name("example.timeoutretry.source").
    Destroy((*source.FileSource[resilience.TimeoutRetrySettings]).Close).
    As[source.Source[resilience.TimeoutRetrySettings]]().As[gs.Runner]()
```

The `As[source.Source[T]]` export is what lets the center inject the source. The `As[gs.Runner]` export is what starts the file watch, and `Destroy` is what stops it at shutdown.

## 8. The report

```go
type State string

const (
    StateReady State = "ready"
    StateFailed State = "failed"
)

type Report struct {
    Root     string    `json:"root"`
    Source   string    `json:"source"`
    Applied  string    `json:"applied"`
    Seen     string    `json:"seen"`
    State    State     `json:"state"`
    Error    string    `json:"error,omitempty"`
    At       time.Time `json:"at"`
    Document any       `json:"document,omitempty"`
}

type Reporter interface {
    Status() Report
}
```

`Report` answers which version is serving and which one arrived last:

- `Applied` is the version that is serving. An empty value means the source's empty document is serving.
- `Seen` is the version that arrived last. It differs from `Applied` after a rejected push.
- `State` is `ready` after a successful apply and `failed` after a rejected one.
- `Error` is the rejection reason, and it is set only when `State` is `failed`.
- `At` is the time of the last apply attempt.
- `Document` is the serving document. It stays at the last good document after a rejected push.

A root's center implements `Reporter`. When the actuator is enabled, `starter-actuator` collects every `Reporter` and serves two endpoints:

- `GET /governance` returns `{"roots":[...]}` with the reports sorted by root name. The query `doc=1` or `doc=true` includes each `Document`. The query `root=<name>` returns one root. A process with no governance root returns `{"roots":[]}`.
- `GET /refresh` lists each root next to the dynamic configuration items.

## 9. Log lines

Messages from this package use the default application tag.

| Message | Level | When |
| --- | --- | --- |
| `<name>: config applied` | Info | A root applied a document. |
| `<name>: config apply failed` | Error | A root rejected a pushed document. |
| `file source: reload failed (keeping last good config)` | Error | The file could not be read or parsed on a reload. |
| `file source: no consumer subscribed; ...` | Warn | `Run` started and no root had subscribed. |
| `file source: create watcher failed` | Error, returned by `Run` | fsnotify could not create the watcher. |
| `file source: watch <dir> failed` | Error, returned by `Run` | The directory could not be added to the watcher. |
| `file source: read <path> failed` | Error, returned by `NewFileSource` | The file could not be read. |
| `source <name>: parse failed` | Error, returned by `Parse` | The reader could not parse the bytes. |
| `source <name>: bind failed` | Error, returned by `Parse` | The document did not bind into `T`. |
