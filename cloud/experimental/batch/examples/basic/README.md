# cloud/experimental/batch Example

Batch job execution and checkpoint-based resume for cloud/experimental/batch.

## Features

- **Two-Phase Execution**: Phase 1 simulates a checkpoint crash; Phase 2 resumes from the checkpoint
- **Checkpoint Resume**: After a crash, restart continues from the last checkpoint
- **Job Registration**: Register batch jobs via the `JobDefinition` interface

## Manual Testing

```bash
cd starter/experimental/cloud/experimental/batch/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

The service keeps running. Press `Ctrl+C` to exit.

Requires Docker to run the full smoke test (depends on Redis).

## Smoke Test

```bash
./check.sh
```

`check.sh` starts MySQL via docker compose, runs the example and verifies checkpoint resume, exit code 0 means pass.