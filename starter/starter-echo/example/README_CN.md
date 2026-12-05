# starter-echo Example

starter-echo 的唯一示例：服务端自身的功能，加上每个 starter 都以同一方式组合的框架能力。

## 功能验证

- **路由**：`/echo/:name` 路径参数 + JSON 响应；`/api/greet` 查询参数路由组
- **中间件**：自定义 `X-App` 响应头；内置 `X-Request-Id` 与按需开启的 `SecureHeaders` 安全头
- **健康检查**：starter 自带的 `/healthz`；actuator 在 `:9370` 提供 `/readyz` 和 `/health`
- **治理**：`conf/admission.properties` 中的入站限流规则把实例限制为 10/s、排队 500ms；并发突发打 `/limited` 会被部分以 HTTP 429 拒绝（`governance.go`）
- **可观测**：OTel 常开。默认 profile 不导出；`otel` profile 把 trace 导出到 Jaeger，并在 `:9370` 提供 Prometheus `/metrics`

## 目录结构

```
main.go                    路由、handler + 自断言冒烟流程
governance.go              入站 admission 根的文件 source
conf/app.properties        默认 profile
conf/app-otel.properties   "otel" profile：OTLP → Jaeger
conf/admission.properties  治理规则（实时监听）
check.sh                   先跑默认，再跑 "otel"
```

## 手动验证

终端 1，启动服务并保持运行（无需外部服务）：

```bash
cd starter-echo/example
go run . -manual
```

终端 2，执行验证命令：

```bash
curl http://localhost:8002/echo/echo
# -> {"message":"Hello, echo"}

curl 'http://localhost:8002/api/greet?name=world'
# -> {"message":"Hi, world"}

curl -v http://localhost:8002/echo/echo 2>&1 | grep -i x-app
# -> X-App: go-spring

curl -v http://localhost:8002/echo/echo 2>&1 | grep -i x-request-id
# -> X-Request-Id: <uuid>

curl http://localhost:8002/healthz
# -> ok

curl http://127.0.0.1:9370/readyz
# -> {"status":"UP"}
```

要在 Jaeger 里看 trace，用 `otel` compose profile 启动 Jaeger，并以 `otel` Spring profile 运行：

```bash
docker compose --profile otel up -d      # Jaeger（:16686 / :4317）
GS_SPRING_PROFILES_ACTIVE=otel go run . -manual
# 发几个请求后打开 http://localhost:16686
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 先以默认 profile 运行示例，再启动 Jaeger 并以 `otel` profile 运行一次（trace 必须到达 Jaeger）。退出码 0 表示通过。
