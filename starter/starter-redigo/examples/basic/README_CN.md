# starter-redigo Example

starter-redigo 的唯一示例：客户端自身的功能，加上每个 starter 都以同一方式组合的框架能力。

## 功能验证

- **Redigo**：字符串（SET/GET）、计数器（INCR）、过期（EXPIRE/TTL）、分块 pipeline（`max-batch-size=2` → 2+2+1 次写入）
- **定制化**：自定义 `Driver` bean 以 `another` 之名与内置 `DefaultDriver` 并存注册，两个实例都用 `driver=another` 选用它，并从配置文件注入输入（`driver.go`）；一个实例通过 discovery 后端寻址（`discovery.go`）
- **治理**：`conf/ratelimit.properties` 中的限流规则把 `cache` 实例的 `INCR` 限制为 5/s；突发请求部分被 `ErrRateLimited` 拒绝，其他命令不受影响（`governance.go`）
- **健康**：连接池的 `health.Indicator` 由 starter-actuator 汇聚到 `:9370`（`/readyz`、`/health`）
- **可观测**：OTel 常开。默认 profile 不导出；`otel` profile 把 trace 导出到 Jaeger，并在 `:9370` 提供 Prometheus `/metrics`

## 目录结构

```
main.go                    核心功能 + 自断言冒烟流程
driver.go                  自定义 Driver bean，配置文件输入
discovery.go               "discovery" 实例使用的静态 discovery 后端
governance.go              限流根的文件 source
conf/app.properties        默认 profile
conf/app-otel.properties   "otel" profile：OTLP → Jaeger
conf/ratelimit.properties  治理规则（实时监听）
check.sh                   先跑默认，再跑 "otel"
```

## 手动验证

需要 Redis（`docker compose up -d`）：

```bash
cd starter-redigo/examples/basic/README_CN.md
docker compose up -d
go run . -manual
```

另开一个终端：

```bash
curl http://127.0.0.1:9370/readyz        # 健康（redis 连接池）
redis-cli get key                        # 冒烟流程写入的值
```

要在 Jaeger 里看 trace，用 `otel` compose profile 启动 Jaeger，并以 `otel` Spring profile 运行：

```bash
docker compose --profile otel up -d      # 额外启动 Jaeger（:16686 / :4317）
GS_SPRING_PROFILES_ACTIVE=otel go run . -manual
# 发几个请求后打开 http://localhost:16686
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Redis，先以默认 profile 运行示例，再启动 Jaeger 并以 `otel` profile 运行一次（trace 必须到达 Jaeger）。退出码 0 表示通过。
