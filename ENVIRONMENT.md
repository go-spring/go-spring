# Go-Spring Runtime Environment

[English](ENVIRONMENT.md) | [中文](ENVIRONMENT_CN.md)

This document covers what you need in order to run the repository locally and verify a change: the toolchain, the workspace, the scripts in daily use, and the example smoke tests. Limits that belong to one particular machine or to an intranet are not written here. For what is broken and which failures are not regressions, see [KNOWN_ISSUES.md](KNOWN_ISSUES.md).

## 1. Toolchain

- `go.work` declares `go 1.27`, so build with a toolchain that is at least that new.
- The `goimports` binary that `scripts/gofmt-all.sh` relies on does not ship with the toolchain. Install it separately with `go install golang.org/x/tools/cmd/goimports@latest`. Build it with a toolchain that is at least as new as the `go` line in `go.work`; an older binary fails to parse newer syntax, and the whole script aborts when it meets such a file.

## 2. Workspace

- The repository root has no `go.mod`. All 365 modules are listed under `use` in `go.work`, and internal dependencies resolve through `go.work`.
- To build one member module from the repository root, write `go build -C <absolute module dir> ./...`.
- A module that is not in `go.work`, such as the ones under `temp/`, builds only with `GOWORK=off`; it points back to this repository through its own `replace`.
- **`go mod tidy` does not work in this repository.** It pulls the published versions of the in-repo modules through the proxy and fails on an unpublished or lagging one. Do not read that error as "the change is broken": `go build ./...` goes through the local tree in `go.work`, so verify with that instead. When you genuinely need to tidy, use `GOWORK=off go mod tidy -e`, and then read the diff: keep only changes to the `require` groups and the `// indirect` marks, and revert everything else (2026-12-25).
- **Building a main package takes the git index lock.** When the toolchain stamps a main package with VCS info it runs `git status` once. `scripts/check-build-all.sh` already passes `-buildvcs=false`. You can pass the same flag when you build a main package yourself, and when you hit `index.lock`, first check whether a background build is running.
- By default, edit in place on the current branch; do not create a worktree (unless the user explicitly asks), and do not proactively offer the worktree option (2026-07-22).
- **Working documents are not committed.** `TODO-*` files at the repository root and the scratch notes and scratch directories under `temp/` stay in the workspace only. `temp/` holds both committed articles and examples and scratch directories that are not ignored, so stage with `git add -u` or confirm file by file, and do not use `git add -A`.

## 3. Scripts in daily use

| Script | What it does | When to run it |
|---|---|---|
| `scripts/gofmt-all.sh` | Normalizes formatting and the two import groups with `goimports`; `--check` reports without rewriting | After changing Go source |
| `scripts/check-config-namespace.sh` | Checks the config family naming; the rule is in `starter/DESIGN.md` §2.2 | After changing a starter's config prefix |
| `scripts/check-schemas.sh` | Checks that `schema.json` matches the `Config` declaration; `-w` regenerates a drifted schema | After changing a `Config` |
| `scripts/check-driver-name.sh` | Checks that the `name` a client-side `Driver` receives stays opaque | After changing `driver.go`, `factory.go`, or `server.go` |
| `scripts/check-ctx-root.sh` | Checks that an orphan ctx root in non-test code goes through `log.RootFields()` | After changing context use in non-test code |
| `scripts/check-bare-go.sh` | Checks that non-test code starts background goroutines through `goutil.Go`, never a bare `go` | After adding or changing a background goroutine |
| `scripts/check-examples.sh` | Runs the example smoke tests; see the next section | When the diff touches an example |
| `scripts/check-control-plane.sh` | Real-backend smoke tests for the config and registry adapters | When a control-plane adapter changes |
| `scripts/check-observability.sh` | Checks the instrumentation rules; the rules themselves are in `starter/DESIGN.md` §3 | It is not part of `check-all.sh`, so run it by hand when observability declarations change |
| `scripts/versions.sh` | BOM version baseline: `check`, `diff`, `apply <module>` | When the change is to `versions.yaml` itself |
| `scripts/check-build-all.sh` | Builds every module in `go.work` | Under the triggers in the next section |
| `scripts/check-all.sh` | The full gate: most of the items above plus `contrib/conformance` | Under the triggers in the next section; one run takes about 15 minutes |
| `scripts/check-go-modules.sh` | Runs `go fix`, `modernize`, and `go test` module by module | It rewrites sources in place, so it is not a read-only gate; do not run it casually |

The `versions` item inside `check-all.sh` is a known failure right now; see [KNOWN_ISSUES.md](KNOWN_ISSUES.md).

## 4. Build and verification scope

Scope builds and tests to the modules the diff touches, which are the module directories of the files listed by `git diff --name-only`. When a Driver or a registration seam changes, add `contrib/conformance` as well. An example the diff touches is verified with `scripts/check-examples.sh <dir|glob>`.

Run the full `scripts/check-build-all.sh` and `check-all.sh` only when the user asks (2026-12-30; until that day a change to a shared kernel or a version bump triggered one as well). A full run costs close to half an hour, 9 minutes of it in the 364-module build, and most of what it finds is the known failures in [KNOWN_ISSUES.md](KNOWN_ISSUES.md), which are fixed in a pass of their own. A change to a shared kernel is covered this way instead: find the modules that import the changed package, by searching for its import path, and vet and test those as well as the changed ones. Then run the target scripts a change can affect, each of which takes seconds: `scripts/check-schemas.sh` after a `Config` change, `scripts/check-ctx-root.sh` after a context change, `scripts/check-bare-go.sh` after a goroutine change, and `scripts/check-driver-name.sh` after a Driver change.

## 5. Example smoke tests

- **The entry point is `smoke.Run(test)` from `cloud/smoke`**, or `smoke.Configure(fn).Run(test)` when properties must be set first. An example does not write its own working-directory switch, readiness wait, or bean lookup; `smoke.Run` handles those. Once `test` returns it prints `SMOKE OK`, sends itself `SIGTERM`, and the process exits with 0.
- **`smoke.Run` finds the example by its own call site.** It changes into the directory of the file that calls it, so `conf/app.properties` is read from the example directory no matter where the example is started from, and a relative path in the example resolves against that directory too. That needs `main.go` to call `smoke.Run` directly and a binary built without `-trimpath`, because both hide the directory from the file name the compiler recorded. A binary run where that directory does not exist keeps the working directory it was started in. `smoke.Run` also runs `test` a fixed 500ms after the application starts, because gs has no signal for "the servers are up", so the servers may still be starting when `test` runs.
- **Every example directory carries a `check.sh`.** The skeleton in use is to source `scripts/smoke/lib.sh`, and then call `smoke_require_docker`, `compose up -d`, one of the wait helpers such as `smoke_wait_healthy`, and `smoke_run_go_example`, and finally `grep` the output for the success marker. `lib.sh` also provides `smoke_wait_tcp`, `smoke_wait_http`, and `smoke_cleanup`.
- **A container is not waited on by its port (2026-12-31).** The example's compose file gives a healthcheck to every container the smoke test waits for, and `check.sh` waits for it with `smoke_wait_healthy <container> <secs>`. When the image carries nothing to probe with, so that no healthcheck can be written, as with a `scratch` image, wait on a readiness endpoint the service publishes, with `smoke_wait_http`; the nats and Nacos examples do this. `smoke_wait_tcp` is for the example's own process. A port opens before the service behind it can serve, and a `smoke_wait_healthy` timeout prints Docker's own probe log, which tells a container that failed to start from a wrong probe command. Give the wait at least the healthcheck's budget, which is `start_period` plus `interval` times `retries`. To check the rule, list the `smoke_wait_tcp` calls and confirm that each one waits on a port the example's own process listens on.
- **A smoke test that did not run is not a pass.** `check-examples.sh` sets `SMOKE_REQUIRE_DOCKER` to 1 by default, so when docker is missing `smoke_require_docker` exits with an error instead of skipping. Only a machine without docker opts out with `SMOKE_REQUIRE_DOCKER=0`, and the summary then counts the skips apart from the passes. In CI there is one job per example.
- **Examples run one at a time.** CI gives each example its own job and `scripts/check-examples.sh` runs serially, and that is the only supported way. Ports are reused across examples on purpose (2379 in 15 examples and 20000 in 7, counting both the ports an example listens on and the ones its compose file maps to the host), so two examples started together on one machine collide: the second fails to bind, keeps running, and its smoke test dials the first example's server and reports an error that does not mention ports. A new example stays in step and reuses the ports its siblings use, and writes a listen address as `127.0.0.1:port` (2026-12-30). The same key is also the address the smoke test dials, and `127.0.0.1:port` is a valid URL, TLS server name and registry address, while a bare `:port` is good for listening only. The exception is an address that gets registered with a registry running in a container, such as the kitex `naming-consul` example: that one stays `:port`, so the registry is handed the host's own IP instead of loopback. Giving every example a port of its own would touch the config, `check.sh`, compose and README of more than half the examples (decided on 2026-12-30).

When you write a new `check.sh`, these are the pitfalls that have been hit before; the header of `scripts/smoke/lib.sh` is worth a read first:

- Give `compose` an explicit project name, such as `-p gs-<name>-example`, or `down -v` tears down the containers another example is using.
- A clean build and a zero exit code do not mean the smoke passed. The verdict is the success marker in the output.
- Commands such as `mqadmin` return 0 even when they fail, so judge the result by the output text.
- In a foreground sandbox the `/dev/tcp` probe always fails, so gate readiness on a probe inside the container, such as `docker exec <container> cqlsh -e "DESCRIBE CLUSTER"`.
