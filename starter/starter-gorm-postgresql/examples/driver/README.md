# starter-gorm-postgresql driver example

Shows the per-instance Driver seam: a custom Driver bean selected by the
entry's `${driver}` key wraps the bundled `DefaultDriver` and customizes the
returned `*gormcore.DB` — here installing an extra gorm plugin — without
touching any other instance. The example self-asserts the stored value and
exits (`SIGTERM`) on success.

> Requires a running PostgreSQL service. `check.sh` starts PostgreSQL via docker compose.

## Run

```bash
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
docker compose up -d postgres
go run . -manual
```
