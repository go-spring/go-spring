# starter-websocket-coder 使用参考

详细使用参考。概览见 [README_CN.md](README_CN.md)。协议语义以
[coder/websocket](https://github.com/coder/websocket) 为准；能力契约见
`go-spring.org/cloud/websocket`。

**激活方式**：出现任意 `spring.websocket.*` 配置即激活
（`gs.Module(gs.OnProperty("spring.websocket"))`）。`backend=coder` 的每个
`spring.websocket.<name>` 条目成为一个实例；`conf.BindByBackend` 只认领这些条目。
**无端口设计**：starter 贡献能力 bean `websocket.Upgrader` 与原始
`*coder.websocket.AcceptOptions`，两者都以实例名为 bean 名。

---

## 1. 完整示例

**router.go**：

```go
package router

import (
    "context"
    "net/http"

    capws "go-spring.org/cloud/websocket"
    "go-spring.org/log"
    "go-spring.org/spring/gs"
)

type Controller struct{}

func (c *Controller) Echo(ctx context.Context, conn capws.Conn) {
    defer conn.Close()
    for {
        mt, msg, err := conn.Read(ctx)
        if err != nil {
            return
        }
        if err = conn.Write(ctx, mt, msg); err != nil {
            return
        }
    }
}

func init() {
    gs.Provide(&Controller{})

    // 注入能力接口，而不是 coder。
    gs.Provide(func(c *Controller, upgrader capws.Upgrader) *gs.HttpServeMux {
        mux := http.NewServeMux()
        mux.Handle("/echo", requireApp(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            conn, err := upgrader.Upgrade(w, r)
            if err != nil {
                log.Error(r.Context(), log.TagAppDef, err, "Failed to upgrade /echo")
                return
            }
            c.Echo(r.Context(), conn)
        })))
        return &gs.HttpServeMux{Handler: mux}
    })
}
```

**conf/app.properties**：

```properties
spring.http.server.addr=:9797
spring.http.server.read-timeout=0
spring.http.server.write-timeout=0
spring.http.server.idle-timeout=0

spring.websocket.ws.backend=coder
spring.websocket.ws.subprotocols=echo.v1
spring.websocket.ws.insecure-skip-verify=false
spring.websocket.ws.origin-patterns=chat.example.com
spring.websocket.ws.compression-mode=1
spring.websocket.ws.compression-threshold=0
```

---

## 2. 装配与时机

```
import starter-websocket-coder
  └─ gs.Module(gs.OnProperty("spring.websocket"))
        └─ conf.BindByBackend[Config](p, "${spring.websocket}", "coder")
              └─ 每个被认领的 <name>：
                   Provide(NewAcceptOptions).Name(<name>)          // 原始 *coder.websocket.AcceptOptions
                   Provide(adapter).Name(<name>)                  // cloud/websocket.Upgrader

gs.Run()
  ├─ 配置绑定：${spring.websocket.<name>} → Config（backend 必填）
  ├─ bean 装配：你的 *gs.HttpServeMux provider 拿到注入的能力 bean
  └─ 运行期：没有 server、端口、生命周期。
```

### 2.2 一次连接逐层走读

1. gs HTTP server 分发到你的 mux。
2. 守卫中间件先于升级运行。
3. `upgrader.Upgrade(w, r)` 调用 coder 的 `websocket.Accept(w, r, *AcceptOptions)`。
4. `capws.Conn.Read/Write` 把 ctx 直接传给 coder，取消与 deadline 原生生效；
   `Close()` 立即关闭连接。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.websocket.<name>.` 下；条目名即 bean 名；key 为精确匹配的 camelCase。

| Key | 类型 | 默认值 | 行为 / 交互 | 配错后果 |
|-----|------|--------|-------------|----------|
| `backend` | string | — | **必填**；必须为 `coder`。 | 缺失/错误 → 不认领；缺失 backend 是绑定错误。 |
| `subprotocols` | []string | — | coder 选择服务端列表中第一个客户端也请求的协议。 | 不匹配 → 无子协议。 |
| `insecure-skip-verify` | bool | `false` | 跳过 coder 的 Origin 校验。 | 仅测试用；生产不安全。 |
| `origin-patterns` | []string | — | 允许的 Origin 模式。 | 未匹配的来源 403。 |
| `compression-mode` | int | `0` | coder 的压缩模式。 | 越高越省流量、越费 CPU。 |
| `compression-threshold` | int | `0` | 触发压缩的最小载荷。 | 0 表示全部压缩。 |

能力未建模的选项请注入原始 `*coder.websocket.AcceptOptions` bean（同名）并自行调用
`websocket.Accept`。

---

## 4. 验证与故障演练

```bash
go run . &
cd example && ./check.sh      # 自断言冒烟
```

示例断言：文本 echo、JSON echo、鉴权守卫、Origin 校验、子协议协商、能力适配器往返。

---

## 5. 排障

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 连接约 5s/60s 后断开 | HTTP server 超时 | 清零 `spring.http.server.*Timeout`。 |
| 浏览器 403 | Origin 不匹配 `origin-patterns` | 加模式，或测试时关闭校验。 |
| 子协议为空 | 客户端/服务端列表无交集 | 对齐列表。 |
| 条目未被认领 | `backend` 缺失或不是 `coder` | 设 `backend=coder`。 |
| 需要未建模的选项 | 如自定义压缩调优 | 注入原始 `*coder.websocket.AcceptOptions` bean。 |

---

## 6. 设计体检

| 指标 | 数值 |
|------|------|
| 配置 key | 6（含 `backend`） |
| 必填 | 1（`backend`） |
| quickstart 外部依赖 | 0 |
| "注意/坑"条数 | 2（server 超时；Origin 校验） |

设计说明：

1. 兄弟 starter `starter-websocket-gorilla` 使用同一 `spring.websocket` 命名空间 +
   `backend=gorilla`；一个条目只属于一个后端。
2. `insecure-skip-verify` 是测试用的明确逃生口，不能成为生产默认。
3. 暂无观测。
