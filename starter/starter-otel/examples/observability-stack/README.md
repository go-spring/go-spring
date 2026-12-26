# starter-otel observability stack example

One small emitter app wired only through `starter-otel` + `log` writes all
three signals:

- a trace over OTLP/gRPC to `127.0.0.1:4317`;
- metrics on `http://127.0.0.1:9090/metrics`;
- a structured JSON log line to `./logs/app.log` carrying `trace_id`/`span_id`.

Only the backend stack changes; the app and its configuration stay the same.
The smoke script asserts the data actually lands in each backend:

| Stack | Compose | Backends | Verified |
| --- | --- | --- | --- |
| classic (default) | `docker-compose.yml` | direct Jaeger + Prometheus + Promtail/Loki | Jaeger trace, Prometheus metric, Loki log |
| `2-collector` | `stacks/2-collector/` | OTel Collector fan-out to Jaeger + Prometheus + Loki | same three backends |
| `3-lgtm` | `stacks/3-lgtm/` | OTel Collector to Tempo + Prometheus + Loki + Grafana | Tempo trace, Prometheus metric, Loki log |
| `5-elastic` | `stacks/5-elastic/` | OTel Collector to Elasticsearch + Kibana | documents in traces/logs/metrics indices |

## Run

```bash
./scripts/smoke-test.sh                 # classic
./scripts/smoke-test.sh 2-collector
./scripts/smoke-test.sh 3-lgtm
./scripts/smoke-test.sh 5-elastic
```

The stack images are cached locally; `smoke-test.sh` tears the compose project
down on exit. For manual exploration, start a stack with its compose file,
run `go run .` from this directory, then open the backend UI:

- Prometheus: http://127.0.0.1:9099
- Jaeger: http://127.0.0.1:16686
- Grafana (collector/LGTM stacks): http://127.0.0.1:3000
- Kibana (Elastic stack): http://127.0.0.1:5601
