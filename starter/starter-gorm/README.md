# starter-gorm

The gorm family core: the shared scaffolding behind every go-spring gorm dialect
starter. Its Go package is `gormcore`.

**Applications never import this module.** There is nothing here to configure
on its own — import a dialect starter (`starter-gorm-mysql`, `-postgresql`,
`-sqlite`, `-sqlserver`, `-clickhouse`) and this module comes along
transitively.

## What it does

Five dialect starters exist, and each one owns its dialect — the `Config` block,
the DSN, TLS/discovery addressing — and the `gs.Module` block that registers its
beans, written out in the starter so a reader sees exactly what it contributes:
one `*DB` plus a paired health indicator per `spring.gorm.<name>` entry whose
`backend` names that dialect. Everything dialect-agnostic lives here, shared by
all five instead of copy-pasted:

- the per-entry construction: open → pool tuning → observe → governance, the
  startup ping helper, and the `*DB` wrapper bean (embeds `*gorm.DB`, so every
  gorm method promotes unchanged);
- the gorm observe plugin — it builds each Create/Query/Update/Delete as a
  `chain.Operation` (its name, `db.system`/`db.operation` labels, SQL statement
  and access tag). The resilience callback wrapping a gorm processor asks the
  plugin for it (`Plugin.Operation(tx, kind)`) and passes that operation
  EXPLICITLY to `chain.Run`. The signals themselves — the call span, the call-
  and attempt-level duration histograms, the in-flight gauge and the one access
  log — are emitted by the `cloud/governance/dataplane/outbound/observe` layer,
  the outermost and only emitter on the executor chain. The plugin emits
  nothing, so it rides the OTel globals and is near-zero overhead without
  `starter-otel`;
- the resilience callbacks — every operation runs under one backend-neutral
  `chain.Executor`, with `gorm.ErrRecordNotFound` counted as success;
- each dialect starter's `Driver`/`DefaultDriver` seam: the entry's `${driver}`
  key selects a Driver bean (default `DefaultDriver`) that builds that
  instance's `*DB`, so per-instance customization wraps `DefaultDriver` and
  customizes the returned DB. The bean is named by its entry alone; the family
  table is shared by every dialect, so an instance name is unique across
  dialects.

## Full reference

[USAGE.md](USAGE.md) is the single shared reference for all five dialect
starters — assembly, config binding, observe, resilience, health, teardown, with
a complete worked project. [USAGE_CN.md](USAGE_CN.md) is the Chinese edition.
Each dialect's own README documents only the DSN/TLS/discovery keys it adds.
