# gs Subproject Conventions

## Debuggability

- Every CLI entrypoint (`gs` itself and every `gs-<tool>` external command) must expose the shared `-v` count flag (`-v`, `-vv`, `--verbose=N`) and honor the level semantics below.
- **level 0**: prints only `[INFO] <label>` step lines.
- **`-v`**: additionally logs the full argv.
- **`-vv`**: additionally streams child stdout/stderr live and logs cwd + exit code.
- AI-driven refactors must not remove, hide, rename, collapse, or reduce these flags to no-ops when "simplifying" the interface — they are the primary way to debug `gs` and its subcommands, in development and in production alike.

## Per-tool protocol code

- Shared protocol pieces each CLI entrypoint must expose — `-v` parsing, `--version` output, `gs.json` reading, placeholder substitution — are implemented in each tool's own module, not extracted into a shared library (`runcmd` stays internal to `gs`).
- The contract lives in these rules; independent implementations per tool are intentional. Small drift between tools is tolerated and is not treated as a defect.
- `gs` tools stay independent of starter modules: do not import a starter (or add a shared library API to a big framework package) just to reuse a small convention such as the governance source's default key/dataId formula. Each side keeps its own implementation; the convention is documented in the rules and drift is tolerated.
