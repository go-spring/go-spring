# gs-schema

`gs-schema` derives a starter's JSON schema from its own Go declarations and
diffs it against the hand-written `schema.json`. It is the first feasibility
step of the T1 "self-describing component" work: it proved how much of the
schema can come from one source (the Config struct), and now also reads a
`starter.Component` declaration and the `ConfigSchema` escape hatch.

It reads the same declaration that wires the starter:

- `conf.BindByBackend[T](p, "${prefix}", impl)` — capability entry, `impl`
  becomes `backend`'s `const`;
- `conf.BindEach(p, "${prefix}", func(name string, c Config) error { ... })` —
  implementation root.

When the starter also declares `starter.Component(...)` in its `starter.go`, the
declaration is read statically and cross-checked against those bindings: the
`Claims` prefixes/backends and `Config` types must match exactly. A mechanism
starter that binds no struct declares its shape with `starter.ConfigSchema`
instead, and the generator emits that schema directly.

## Naming rule

A component declaration must set `Kind`, and every claim prefix must be
`spring.<Kind>` or a descendant of it (`lock-redis` → Kind `lock`, prefix
`spring.lock`; `gorm-mysql` → Kind `gorm`, prefix `spring.gorm` with
`backend=mysql`). This is
the family-shape rule `scripts/check-config-namespace.sh` enforces, now a hard
failure for Component-enabled starters; the script keeps covering the rest until
they migrate.

From the bound type(s) it derives `properties`, `type`, `default`, `const`,
`enum`, `required`, nested objects/arrays, and descriptions from field doc comments —
including embedded structs from other packages. It never executes the starter.

## Build

The tool is a standalone module; build it outside the workspace:

```bash
cd gs/gs-schema && GOWORK=off go build -o "$(go env GOPATH)/bin/gs-schema" .
```

`gs` dispatches `gs schema ...` to the `gs-schema` binary next to the `gs`
executable (the same directory `gs` scans for external tools).

## Usage

```bash
# Diff the generated schema against <dir>/schema.json
gs-schema -dir starter/starter-lock-redis

# CI gate: fail when the committed schema is stale or conflicts with the code
gs-schema -dir starter/starter-lock-redis -check

# Print the generated schema
gs-schema -dir starter/starter-kafka -json

# Regenerate the schema (object-level prose is preserved)
gs-schema -dir starter/starter-lock-redis -write

# Check a hand-written USAGE config table against the derived schema
gs-schema -dir starter/starter-lock-redis -docs starter/starter-lock-redis/USAGE.md

# Emit the static component catalog for the whole repo (DesignPlan input)
gs-schema -catalog starter > catalog.json
```

`-v`/`-vv`/`--verbose=N` follow the shared gs verbosity convention.

Repo-wide gate: `bash scripts/check-schemas.sh` (add `-w` to regenerate drift).

## Component catalog

`-catalog <root>` walks every directory under `<root>` that carries a
`schema.json` and emits one JSON entry per starter: `name`, `kind`, `claims`,
`configs`, `schema` path, and whether the entry comes from a
`starter.Component` declaration or was derived from the bindings. It is the
static counterpart of the actuator's `/components`, meant as input to the
DesignPlan "component selection" step. A starter whose dependencies fail to
type-check is listed under `skipped` with the error, so one broken module does
not hide the rest of the catalog.

## Docs check

`-docs <USAGE.md>` verifies the hand-written config table against the derived
schema. The table is curated prose — rows may be merged (`read-timeout /
write-timeout`) and not every schema key is documented — so only a contradiction
fails: a documented key whose type or default disagrees with the schema. Schema
keys the table does not mention are printed as warnings but do not fail the
check. The key column may be headed `Key` or `Segment`; a document with no such
table is skipped.

## Status

The 86 starters that bind a config struct or declare a `ConfigSchema` are
generated and `-check`-clean. The 8 starters that describe a mechanism rather
than a config struct (config providers, governance sentinel, gateway) still
carry a hand-written schema and are skipped; they are the natural input for a
future declarative model.

## Current limitations (deliberate)

- Cross-field `Validate()` rules cannot be expressed in JSON Schema; they stay
  prose.
- Free-form prose is kept from the existing file: object-level descriptions
  always win, and a hand-written leaf description is kept when the code has no
  doc comment.
- Only the tag forms used today are mapped (`$ == 'x'`, `$ != ''`, and a chain of
  `$ == 'x'` comparisons as an enum); other expressions are left out rather than
  guessed.
- `starter.ConfigSchema` is read from the composite literal (Title, Type,
  Description, Const, Required, Properties); a shape computed at runtime is
  rejected rather than silently carried.
