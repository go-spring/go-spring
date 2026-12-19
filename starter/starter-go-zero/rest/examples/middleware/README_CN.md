# starter-go-zero/rest 中间件示例

[English](README.md) | [中文](README_CN.md)

展示 starter 模型里中间件的位置：

- go-zero 的内置中间件（recovery、log、timeout、stats、MaxBytes 等）由
  `conf/api.yaml` 的原生 `RestConf` 切换，属于配置，不是 starter 代码。
- 应用自己的中间件在 `Server` bean 里通过 `s.Use` 安装到活的 server 上，位置是 `Build` 调完 `NewInstance` 之后。

## 讲了什么

**1. `s.Use` 追加到 go-zero 的原生链。** 应用中间件运行在内置链内部，starter
不额外规定顺序：

```go
s.Use(counting)
s.Use(requestID)
s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/greet", Handler: greet})
s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/panic", Handler: boom})
```

**2. recovery 是 go-zero 的。** `/panic` 故意 panic。go-zero 内置的 recovery
中间件把它变成 500，进程继续服务，下一次 `/greet` 成功。starter 什么都不装。

**3. 自测证明中间件真的执行。** 中间件后的计数器与 `x-request-id` 响应头说明
中间件确实运行，而不只是路由存在。

## 路由

| 路由 | 结果 |
| --- | --- |
| `GET /greet?name=world` | `200 {"message":"Hi, world"}`，带 `x-request-id` |
| `GET /panic` | `500`，由 go-zero 原生 recovery 处理 |
| `GET /greet?name=after` | `200`，证明 server 在被 panic 后仍然存活 |

## 冒烟测试

```bash
./check.sh
```

示例自断言上表三行并打印 `SMOKE OK`，无需外部服务。
