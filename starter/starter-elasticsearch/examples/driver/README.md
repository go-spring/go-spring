# starter-elasticsearch driver example

Shows the per-instance Driver seam: a custom Driver bean selected by the
entry's `${driver}` key wraps the bundled `DefaultDriver`. The example builds
its client through `AnotherESDriver`, runs HealthCheck and Index/Get, and
asserts the custom driver was invoked.

> Requires a running Elasticsearch service. `check.sh` starts Elasticsearch via
> docker compose.

## Run

```bash
./check.sh   # the smoke test
```
