# contrib Directory Conventions

This document describes the directory and file conventions that the projects
under `contrib/` follow. These are **runnable examples**, not reusable
starter modules.

## 0. What belongs here

Nothing that a starter example can show. The starters own the framework story —
one single-process, self-asserting example per capability under
`starter/<family>/examples` (protocol and IDL variants included: kitex has
thrift, protobuf and generic examples; go-zero has rest, websocket and zrpc) —
and `contrib/` keeps only what is not a framework tour:

- **conformance/** — two-process e2e probes against Go-Spring's own adapters,
  plus the cross-starter contract tests under `conformance/starters`.

  A contract shared by a family of backends lives in one shared conformance
  probe that selects the backend (by configuration or a backend argument), and
  every backend that can run in smoke wires that probe into its example
  `check.sh`; do not copy a probe into each starter. A probe kept in one
  starter leaves the other backends' drift untested, and a copy per starter
  drifts with every backend's own edits. `conformance/config` (config-edge
  contracts for all config starters) and `conformance/discovery/both`
  (portability across discovery backends) are the examples.

When a starter example gains a capability a contrib project shows, compare the
two, fold anything still missing into the starter example, and delete the contrib
project. 2026-12-17: `kitex/*`, `go-kratos/*`, `go-zero/*` and `goframe/*` were
removed this way — the ones with a starter counterpart after comparison, the
rest after being ported (`kitex/protobuf` and `kitex/generic` became
`starter-kitex/examples/protobuf` and `examples/generic`, `go-zero/greet-ws`
became `starter-go-zero/rest/examples/websocket`); `observability/` (a dubbo
Triple app against four MTL backend stacks) merged into
`starter-dubbo/examples/observability-stack`, whose `stacks/` now holds the
alternative backends; `observability-gorm/` (starter-otel + starter-gorm-mysql,
asserting GORM db spans and operation metrics) folded into the `otel` profile of
`starter-gorm-mysql/examples/basic/discovery.go`; `discovery/consul` folded
into `starter-kitex/examples/naming-consul` (its protobuf dual-transport note
moved to that example's README) and was deleted. `trpc-go/` had been extracted whole into
`starter/starter-trpc` earlier.

## 1. Grouping

```
contrib/
└── conformance/            # e2e probes (discovery, e2e-http) + shared contract probes (config, starters)
```

## 2. Project layout (a two-process project)

`conformance` projects follow the consumer/provider layout below, with the same
`conf/app.properties` + `check.sh` shape.

```
contrib/<theme>/<project>/
├── README.md               # English (canonical)
├── README_CN.md            # Chinese translation
├── .gitignore              # optional
├── go.mod                  # every project owns its own module
├── go.sum
├── idl/                    # IDL + generated code + codegen script
│   ├── <name>.thrift       # the IDL source
│   ├── <name>/...          # generated stubs (DO NOT EDIT)
│   └── gen.sh              # regenerates idl/<name>/ from the IDL
├── provider/               # the long-lived server
│   ├── server.go           # hand-wired native server + registration
│   ├── main.go             # gs.Run()
│   └── conf/app.properties # provider config (server role)
├── consumer/               # one-shot client: calls provider, asserts, exits
│   ├── main.go             # client bean + gs.Run()
│   └── conf/app.properties # consumer config (client role)
├── scripts/
│   └── smoke-test.sh       # brings up backends+provider, runs consumer, tears down
├── docker/                 # optional: config for backend stack
└── docker-compose.yml      # optional: local backends (registry, observability)
```

### Standard files

- `README.md` + `README_CN.md` — every project ships both; English is canonical.
- `provider/main.go` & `consumer/main.go` — entrypoints. Long-lived providers call
  `gs.Run()`; short-lived probes drive their assertion through `smoke.Run()`.
- `provider/conf/app.properties` & `consumer/conf/app.properties` — config lives
  in properties, not hard-coded in `main()`. Server vs client role is set here.
- `scripts/smoke-test.sh` — the standard smoke test name across all projects.
- `idl/gen.sh` — regenerates code from the IDL. Generated files are checked
  in and marked **DO NOT EDIT**.

## 3. Naming conventions

- **Module path**: `go-spring.org/<theme>/<variant>` (or a single
  `go-spring.org/<theme>` module).
- **Smoke test**: always `scripts/smoke-test.sh`.
- **Codegen script**: `gen.sh`, normally under `idl/`.

## 4. What NOT to add

contrib projects exist only for **smoke testing + integration demonstration**.
Do not add deployment scaffolding (`build.sh`, `bootstrap.sh`, extra `script/`
dirs). Keep it to `smoke-test.sh` / `gen.sh` and source.
