# starter-iotdb driver example

[English](README.md) | [中文](README_CN.md)

Shows the per-instance Driver seam: a custom Driver bean selected by the
entry's `${driver}` key wraps the bundled `DefaultDriver`. The example builds
its client through `AnotherIoTDBDriver`, runs HealthCheck and a Tablet/Query
round-trip, and asserts the custom driver was invoked.

> Requires a running IoTDB service. `check.sh` starts IoTDB via docker compose.

## Run

```bash
./check.sh   # the smoke test
```
