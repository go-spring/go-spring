# starter-redigo driver example

Shows the per-instance Driver seam: a custom Driver bean selected by the
entry's `${driver}` key is fed from config-file input (`spring.example.*`) and
builds the pool through the bundled `DefaultDriver`. The example runs PING and
SET/GET, prints pool stats, and asserts the custom driver was invoked.

> Requires a running Redis service. `check.sh` starts Redis via docker compose.

## Run

```bash
./check.sh   # the smoke test
```
