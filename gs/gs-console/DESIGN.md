# gs-console Design

`gs-console` lives in the `gs/` tooling layer as a standalone external `gs` command (`gs console`). It is a stateless, browser-based governance rule publisher — deliberately not a persistent control plane.

## Boundaries

- **Owns**: the 6-root YAML editor UI, starter-aligned default address derivation, pre-publish validation via `source.Parse[T]`, thin `Get`/`Put` adapters for `file` / `etcd` / `nacos`, and a `/governance` CORS proxy.
- **Does not own**: persistence, RBAC, audit logs, version history, or rollout orchestration. Those remain owned by the configuration backend (Nacos / etcd / Git).
- **Never enters application binaries**: `gs-console` is a standalone developer/operator tool, never a `starter/` and never registers beans.

## Architecture

- **Single source of truth for validation**: `validate.go` calls `cloud/governance/capability/source.Parse[T]` against the real Go document types (`loadbalance.Settings`, `resilience.TimeoutRetrySettings`, `resilience.RateLimitSettings`, `resilience.BreakerSettings`, `admission.Settings`, `fault.Document`). There is no duplicated schema or JS-side validator to drift.
- **Single backend seam**: `Publisher` (`Get`, `Put`) isolates the HTTP API from storage backends. `Dispatcher` routes by `BackendConfig.Kind` (`file`, `etcd`, `nacos`) and fails fast on unknown kinds.
- **Short-lived backend clients**: each `etcd` or `nacos` request creates and closes its own client under the request timeout so switching endpoints or credentials in the UI leaves no idle connections or goroutines behind.
- **Atomic file writes**: `filePublisher.Put` writes a sibling temp file and renames it into place so `source.FileSource` never reads a half-written document.
- **Zero frontend toolchain**: `web/index.html` is a single self-contained page embedded via `//go:embed`, working offline and air-gapped.
