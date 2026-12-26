# starter-gorm-sqlite driver example

Shows the per-instance Driver seam: a custom Driver bean selected by the
entry's `${driver}` key wraps the bundled `DefaultDriver` and customizes the
returned `*gormcore.DB` — here installing an extra gorm plugin — without
touching any other instance. The example self-asserts the stored value and
exits (`SIGTERM`) on success.

> No docker needed — SQLite is in-process.

## Run

```bash
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
go run . -manual
```
