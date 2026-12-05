# starter-websocket-gorilla 使用参考

详细使用参考。概览见 [README_CN.md](README_CN.md)。协议语义以
[gorilla/websocket](https://github.com/gorilla/websocket) 为准；能力契约见
`go-spring.org/cloud/websocket`。

**激活方式**：出现任意 `spring.websocket.*` 配置即激活
（`gs.Module(gs.OnProperty("spring.websocket"))`）。`backend=gorilla` 的每个
`spring.websocket.<name>` 条目成为一个实例；`conf.BindByBackend` 只认领这些条目。
**无端口设计**：starter 贡献能力 bean `websocket.Upgrader` 与原始 `*gorilla.Upgrader`，
两者都以实例名为 bean 名。

---

## 1. 完整示例

**router.go** —— 应用的整个 WebSocket 面：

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

    // 注入能力接口，而不是 gorilla。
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
# --- HTTP server 拥有端口（starter-websocket-gorilla 不拥有） ------------------------
spring.http.server.addr=:9696
# 长连接：清零 server 超时，否则会在流中途切断。
spring.http.server.read-timeout=0
spring.http.server.write-timeout=0
spring.http.server.idle-timeout=0

# --- 一个 upgrader 实例（key 为精确匹配的 camelCase） ------------------------
spring.websocket.ws.backend=gorilla
spring.websocket.ws.handshake-timeout=10s
spring.websocket.ws.read-buffer-size=1024
spring.websocket.ws.write-buffer-size=1024
spring.websocket.ws.enable-compression=true
spring.websocket.ws.allowed-origins=http://127.0.0.1:9696
spring.websocket.ws.subprotocols=echo.v1
```

---

## 2. 装配与时机

```
import starter-websocket-gorilla
  └─ gs.Module(gs.OnProperty("spring.websocket"))
        └─ conf.BindByBackend[Config](p, "${spring.websocket}", "gorilla")
              └─ 每个被认领的 <name>：
                   Provide(NewUpgrader).Name(<name>)            // 原始 *gorilla.Upgrader
                   Provide(adapter).Name(<name>)                // cloud/websocket.Upgrader

gs.Run()
  ├─ 配置绑定：${spring.websocket.<name>} → Config（backend 必填）
  ├─ bean 装配：你的 *gs.HttpServeMux provider 拿到注入的能力 bean
  └─ 运行期：没有 server、端口、生命周期或 shutdown hook——连接生命周期归 gorilla/websocket。
```

### 2.2 一次连接逐层走读

1. gs HTTP server 分发到你的 mux。
2. 守卫中间件先于升级运行。
3. `upgrader.Upgrade(w, r)`：origin 校验、子协议协商、握手超时按 `gorilla` 后端的配置执行。
4. handler 通过 `capws.Conn` 收发：`Read(ctx)` 返回 `(MessageType, []byte, error)`，
   `Write(ctx, typ, payload)` 发一条消息。ctx 的 deadline 会变成底层读写 deadline；
   无 deadline 的取消由下一次操作观察到。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.websocket.<name>.` 下——条目名即 bean 名；key 为**精确匹配的 camelCase**。

| Key | 类型 | 默认值 | 行为 / 交互 | 配错后果 |
|-----|------|--------|-------------|----------|
| `backend` | string | — | **必填**；必须为 `gorilla`，选择实现。 | 缺失/错误 → 本 starter 不认领；缺失 backend 是绑定错误。 |
| `handshake-timeout` | duration | `10s` | 服务端握手读取超时。 | 过低会掐死慢客户端。 |
| `read-buffer-size` | int | `1024` | 读缓冲。 | 过小 → 碎片读；过大 → 每连接内存。 |
| `write-buffer-size` | int | `1024` | 写缓冲。 | 同上。 |
| `enable-compression` | bool | `false` | permessage-deflate（RFC 7692），客户端也需协商。 | 客户端不支持时退化为普通帧。 |
| `subprotocols` | []string | — | 按偏好顺序通告，客户端第一个匹配者胜出。 | 不匹配 → 连接无子协议（静默）。 |
| `allowed-origins` | []string | — | 空保持同源策略；否则精确匹配白名单；`*` 全接受。 | 未列出的来源升级时 403。 |

能力未建模的行为（自定义 `CheckOrigin` 函数、`Error` 钩子）请注入原始 `*gorilla.Upgrader`
bean（同名）并直接升级。

---

## 4. 验证与故障演练

```bash
go run . &
curl -si -H 'X-App: go-spring' 'localhost:9696/echo'    # 无升级头时 400/426
cd example && ./check.sh                                # 自断言冒烟
```

示例断言：文本 echo、JSON echo、鉴权守卫、子协议协商、能力适配器往返。

---

## 5. 排障

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 连接约 5s/60s 后断开 | 内置 HTTP server 超时 | 清零 `spring.http.server.*Timeout`。 |
| 浏览器连接 403 | Origin 不在 `allowed-origins` | 加入精确 Origin；`*` 仅用于公开端点。 |
| 子协议为空 | 客户端协议与服务端 `subprotocols` 无交集 | 对齐列表。 |
| key 似乎被忽略 | camelCase 精确匹配 | 使用 tag 的原样拼写。 |
| 需要自定义 CheckOrigin | 没有对应配置键 | 注入原始 `*gorilla.Upgrader` bean。 |
| 条目未被认领 | `backend` 缺失或不是 `gorilla` | 设 `backend=gorilla`。 |

---

## 6. 设计体检

| 指标 | 数值 |
|------|------|
| 配置 key | 7（含 `backend`） |
| 必填 | 1（`backend`）；调优 key 全可选 |
| quickstart 外部依赖 | 0 |
| "注意/坑"条数 | 2（server 超时；CheckOrigin 上限） |

设计说明：

1. camelCase key 偏离仓库的 kebab-case 约定——精确匹配下 kebab 变体会静默失效。
2. 兄弟 starter `starter-websocket-coder` 使用同一 `spring.websocket` 命名空间 +
   `backend=coder`；一个条目只属于一个后端。
3. 暂无观测：升级失败计数是最自然的下一项信号。
