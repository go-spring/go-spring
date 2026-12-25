# starter-admin-ui

[English](README.md) | [中文](README_CN.md)

> 面向 Go-Spring 的轻量"Spring Boot Admin 等价物":一个自包含的 HTML 看板,
> 定时轮询一组应用实例的 `starter-actuator` 端点,聚合渲染集群健康状态。

`starter-admin-ui` 自持一个独立的 HTTP 端口(配置 `spring.admin-ui.addr` 才激活,
`spring.admin-ui.enabled` 默认为 `true` 用于显式关闭),后台协程按周期并发拉取每个
配置实例的 `/health`、`/readiness`、`/startup`、`/info`、`/components`,以顶部汇总
+ 一行一个实例的表格展示状态色标(含 `DEGRADED`)、组件级就绪明细、可折叠的声明组件
目录与构建信息。

## 定位——什么时候用这个

在 K8s 部署里,聚合监控的标准做法是 **Prometheus + Grafana**(见本仓库
`starter/starter-dubbo/examples/observability-stack/`,其 `stacks/` 含 Grafana 栈)。那套栈有时序历史、告警、丰富仪表盘,是推荐默认。
本 starter 刻意收窄范围,适用场景:

- 没有 Prometheus/Grafana,或者对当前部署过重。
- 想在几个 pod 之间要一个一眼扫过去的单页视图(私有化/内网集群)。
- 新环境冒烟起步阶段,先要个粗略看板,再慢慢接完整可观测栈。

本 starter **不是** Spring Boot Admin 的功能对齐复刻;它用 Go 惯用法达成
"等价效果"(轮询 actuator、渲染状态表)——一页 HTML、一个轮询协程、零第三方
依赖。理由详见 [DECISION.md](DECISION.md)。

## 安装

```bash
go get go-spring.org/starter-admin-ui
```

## 快速开始

### 1. 导入包

参见 [main.go](examples/basic/wiring_test.go/main.go)。

```go
import _ "go-spring.org/starter-admin-ui"
```

### 2. 配置看板

在项目的[配置文件](examples/basic/wiring_test.go/conf/app.properties)里加入:

```properties
# 配置 addr 即激活 starter(enabled 默认 true,可设为 false 关闭)。
spring.admin-ui.addr=:9280
spring.admin-ui.instances[0]=http://10.0.0.1:9370
spring.admin-ui.instances[1]=http://10.0.0.2:9370
spring.admin-ui.interval=10s
spring.admin-ui.timeout=3s
spring.admin-ui.title=Go-Spring Admin

# 可选的看板入口鉴权(token,或 username+password 二选一)。addr 绑定非 loopback
# 接口时建议配置;不配置则启动时打告警。
# spring.admin-ui.token=s3cret
# spring.admin-ui.username=admin
# spring.admin-ui.password=pw

# 可选的轮询目标鉴权,发往开启了鉴权的 starter-actuator 实例
# (poll-token,或 poll-username+poll-password 二选一)。
# spring.admin-ui.poll-token=actuator-secret
# spring.admin-ui.poll-username=ops
# spring.admin-ui.poll-password=pw
```

每个 `instances[i]` 必须是合法的 `http`/`https` base URL(不允许在 URL 中内嵌用户名
密码,请改用 `poll-token` 或 `poll-username`/`poll-password`)——轮询时会自动拼上
`/health`、`/readiness`、`/startup`、`/info`、`/components`。`instances` 为空时看板
仍然可访问,只是显示"未配置实例"。

### 3. 打开看板

```bash
open http://127.0.0.1:9280/
```

页面通过 `<meta http-equiv="refresh">` 按 `spring.admin-ui.interval` 自动刷新。
没有 CDN、没有外部资源拉取——一整页 HTML 从嵌入模板渲染,离线环境可直接使用。

## 端点

| 端点 | 方法 | 用途 |
| --- | --- | --- |
| `/` | GET | HTML 看板:顶部汇总与聚合状态表(精确匹配根路径,未知路径返回 404)。 |
| `/api/status` | GET | 同一快照的 JSON 版本,供脚本/集成使用。 |

JSON 载荷示例:

```json
{
  "polled_at": "2026-07-19T09:45:14Z",
  "instances": [
    {
      "base": "http://10.0.0.1:9370",
      "health": "UP",
      "readiness": "UP",
      "startup": "UP",
      "components": [{ "name": "mysql:orders", "status": "UP" }],
      "catalog": [{ "name": "lock-redis", "kind": "lock", "claims": ["${spring.lock} (backend=redis)"] }],
      "go": "go1.27",
      "module": "examples/basic/wiring_test.go.com/orders",
      "version": "v1.2.3",
      "revision": "deadbeef1234567890abcdef",
      "build_time": "2026-07-19T00:00:00Z"
    }
  ]
}
```

## 工作原理

- 单个后台协程按 `spring.admin-ui.interval` 触发轮询。
- 每轮对全部实例并发发起请求,且单实例的 5 个端点同样并发拉取,每次 HTTP 调用受
  `spring.admin-ui.timeout` 约束。
- 结果作为快照写入 `RWMutex` 保护的字段;HTTP handler 只读快照,永远不阻塞
  在实时轮询上,页面加载时长与实例健康无关。
- 不可达或鉴权不匹配的实例显示为 `DOWN` 并附带错误信息(如 `HTTP 401` 或
  `connection refused`),不会把看板本身搞挂。
- `/readiness` 关键依赖异常或 drain 时返回 `503`,非关键依赖异常时返回 `200` +
  `DEGRADED`——轮询保留响应体,正确渲染对应色标。

## 优雅关停

本 starter 参与框架的 server 生命周期:`Stop()` 立即取消轮询 context(打断所有在途
HTTP 请求),等待轮询协程退出,再调用 `http.Server.Shutdown`。没有 `PreStop` 钩子——
看板是运维工具,不是被探针目标,drain 时无需翻转状态。

## 配置项

| 属性 | 默认值 | 说明 |
| --- | --- | --- |
| `spring.admin-ui.enabled` | `true` | 总开关。设为 `false` 时即使配置了 `addr` 也不启动 server。 |
| `spring.admin-ui.addr` | *(无——必填)* | 监听地址;配置它即激活 admin-ui server。与主 HTTP server(`:9090`)、actuator(`:9370`)、pprof(`:9981`)刻意错开。 |
| `spring.admin-ui.token` | *(空)* | 设置后每个访问看板的请求需带 `Authorization: Bearer <token>`;优先于 `username`/`password`。 |
| `spring.admin-ui.username` / `spring.admin-ui.password` | *(空)* | 两者都设置时启用看板 HTTP Basic 鉴权(只设其一启动报错)。非 loopback 绑定且无任何凭证时,启动打告警。 |
| `spring.admin-ui.poll-token` | *(空)* | 可选,轮询目标 actuator 时携带的 Bearer token;优先于 `poll-username`/`poll-password`。 |
| `spring.admin-ui.poll-username` / `spring.admin-ui.poll-password` | *(空)* | 可选,轮询目标 actuator 时携带的 HTTP Basic 凭证(只设其一启动报错)。 |
| `spring.admin-ui.instances` | *(空)* | 要轮询的 `http`/`https` actuator base URL 列表(禁止在 URL 内嵌凭证)。 |
| `spring.admin-ui.interval` | `10s` | 轮询周期(须 `> 0`),同时驱动页面自动刷新。 |
| `spring.admin-ui.timeout` | `3s` | 单个实例单个端点的 HTTP 超时(须 `> 0`)。 |
| `spring.admin-ui.title` | `Go-Spring Admin` | 看板标题,便于给不同环境的看板打上环境名。 |

## 设计说明

* **实例列表是静态的。** 不接 discovery——目标集合就是
  `spring.admin-ui.instances`,面向已知的小规模实例集(私有化/临时 bring-up),
  不是全集群扫描。
* **启动期就服务。** 与 actuator 一致,它不阻塞在就绪信号上,运维可以观察聚合
  状态翻转。
* **每轮 sweep 上限 = 轮询周期。** 因此拥塞实例绝不会让相邻 sweep 交叠。
* **部分失败照常渲染,不抛错。** `/info` 与 `/components` 失败被忽略;探针端点接受
  `200`/`503` 状态体,对 `401`/`404` 等异常状态码直接报出行级错误。单个目标坏掉不会
  拖垮看板。
* **刷新的下限与稳定顺序。** 亚秒 `interval` 会被钳到 HTML meta refresh 的 1s
  下限;行按 base URL 排序,刷新之间不抖动。

## License

本项目基于 Apache License 2.0 开源。
