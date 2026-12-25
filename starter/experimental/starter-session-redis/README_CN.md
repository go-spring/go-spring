# starter-session-redis

[English](README.md) | [中文](README_CN.md)

`starter-session-redis` 为 Go-Spring 应用贡献一个 Redis 后端的
[`session.SessionStore`](../../../cloud/experimental/session) bean,使 HTTP 会话可在多副本间共享:
副本 A 写入,副本 B 读取——这是 Spring Session 的等价能力,用「中间件 + 配置」达成,
而非照搬 `@EnableRedisHttpSession` 注解体系。

它遵循 *Contributor*(贡献者)形态(见 [starter/DESIGN.md](../../DESIGN.md)):starter
不开端口、自身不持有客户端。它复用 `starter-redigo` 注册的 `*gredis.Client` bean,
在框架中立的 `session.SessionStore` 缝隙背后贡献 bean。所有会话后端共用 `spring.session`
表,用 `backend` 值选择实现,与 `spring.lock` / `spring.gorm` 完全一致;因此切换到
其它后端(如 [`starter-session-memory`](../starter-session-memory/))只是一次
blank-import 的替换——业务代码不变。

## 安装

```bash
go get go-spring.org/starter-session-redis
```

## 快速开始

### 1. 同时导入两个 starter

```go
import (
    _ "go-spring.org/starter-redigo"
    _ "go-spring.org/starter-session-redis"
)
```

### 2. 先配置 Redis 客户端,再配置引用它的会话存储

```properties
# 由 starter-redigo 管理的 Redis 客户端。
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379

# 绑定到该客户端的会话存储。`backend` 选择实现;`client` 即上面的 redis 实例名。
spring.session.web.backend=redis
spring.session.web.client=cache
spring.session.web.key-prefix=myapp:session:
```

`backend` 与 `client` 属性都是**必填**的。缺 `backend` 报 `backend is required`;
缺 `client` 则启动失败(fail-fast)——starter 拒绝静默回退到某个任意的 Redis 实例。

### 3. 注入存储并挂载会话中间件

存储以 `session.SessionStore` 接口导出,bean 名就是裸实例名 `web`(后端名不出现在 bean 接线里)。
把它交给 `session.Manager` 并包裹你的
handler;中间件会从请求 Cookie 解析 session id,把会话加载进 context,并在响应头
发送前写回。

```go
import (
    "net/http"

    "go-spring.org/spring/gs"
    "go-spring.org/cloud/experimental/session"
)

gs.Provide(func(store session.SessionStore) *gs.HttpServeMux {
    mgr := session.NewManager(store, session.Options{
        CookieName:  "SESSION",
        IdleTimeout: 30 * time.Minute, // 滑动续期:每次请求都刷新
        Secure:      true,             // 生产环境仅经 HTTPS 传输
    })

    mux := http.NewServeMux()
    mux.HandleFunc("/cart/add", func(w http.ResponseWriter, r *http.Request) {
        s, _ := session.FromContext(r.Context())
        s.Set("item", r.URL.Query().Get("item"))
    })
    mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
        s, _ := session.FromContext(r.Context())
        s.RenewID()               // 认证后换 id——防会话固定攻击
        s.Set("user", "alice")
    })

    return &gs.HttpServeMux{Handler: mgr.Middleware(mux)}
}, gs.TagArg("web"))
```

由于中间件只面向 `session.SessionStore`,多个副本上的多个 `Manager` 只要背靠同一个
Redis,就能透明地共享会话状态。

## 配置

所有配置项位于 `spring.session.<name>`(`backend=redis`)之下:

| 配置项       | 默认值      | 说明                                                                    |
|--------------|-------------|-------------------------------------------------------------------------|
| `backend`    | —           | **必填。** 实现选择器,此处只能是 `redis`。                               |
| `client`     | —           | **必填。** `spring.redis.<client>` 下 `*gredis.Client` bean 的名字。   |
| `key-prefix` | `session:`  | 拼在每个 session id 前,使多个应用可安全共享同一个 Redis 实例。          |

Cookie 名称、路径、`Secure`、`SameSite` 以及空闲超时都在构建 `Manager` 时通过
`session.Options` 设置——它们是 HTTP 关注点而非存储关注点,故随中间件走,而不放在
存储配置里。

## 行为特性

* **跨副本共享**——会话以其 id 存在 Redis 中;任何收到该 Cookie 的副本都能加载到
  同一个会话。
* **滑动续期**——每个携带会话的请求都会把 Redis key 的 TTL(以及 Cookie 的
  `Max-Age`)刷新为空闲超时;活跃会话因此保持存活,空闲会话在最后一次请求后恰好
  `IdleTimeout` 过期。
* **防会话固定**——`Session.RenewID()` 轮换 id(删除旧的 Redis 条目)并保留属性;
  登录成功后立即调用。
* **惰性分配**——从不写会话的访客不会拿到 Cookie,也不会创建 Redis 条目;id 在第一次
  `Set` 时才签发。
* **安全 id**——256 位 `crypto/rand`,id 不可猜测。
* **fail-fast 配置**——缺失 `backend` 或 `client` 直接拒绝启动,而不是等到第一次读会话才暴露。

## 设计说明

* **本 starter 只提供存储。** Cookie 解析、惰性分配、写回与 `Manager` 中间件都在 `cloud/experimental/session`；本 starter 只把一条配置映射为一个 `SessionStore`，仅此而已。
* **bean 只以实例名命名。** 所有会话后端都从共享的 `spring.session` 表向同一个 `session.SessionStore` 缝隙贡献 bean，因此一个名字就是一条配置，两个后端不可能注册出相同的（名字，`SessionStore`）组合。
* **一个实例对应一个具名 Redis 客户端。** `SessionStore` 复用 `client=` 指名的 `*gredis.Client` bean；客户端生命周期归 `starter-redigo`，因此这里没有 destroy 钩子。
* **会话以 JSON 存储。** 存储实现较窄的 `ByteStore` 接缝，并由 `FromByteStore` 抬升——它把 `sessionData{Attributes, CreatedAt}` JSON 编码，因此会话属性必须可被 JSON 序列化。
* **生命周期就是 Redis key TTL。** 每次保存都写入一个 key TTL；过期与滑动续期由 Redis 强制，`redis.Nil` 映射为未命中——没有单独的清扫器在跑。
* **会话 Cookie 恒为 HttpOnly。** `Manager` 不提供开关：JavaScript 可读的会话 cookie 基本总是 bug，且 `bool` 零值无法区分显式的 `false`。

## 测试

* `go test ./...` 只覆盖接线与契约：配置绑定、bean 注册、`Store` 到
  `session.SessionStore` 的抬升。使用替身实现，不需要 Redis。
* 真实 Redis 行为——跨副本共享、带前缀的 key 布局与 TTL、id 轮换、空闲过期——
  由自校验的 [`examples/basic/wiring_test.go/`](examples/basic/wiring_test.go) 证明。执行 `examples/basic/wiring_test.go/check.sh`（docker compose）
  或对着本地 Redis 执行 `cd examples/basic/wiring_test.go && go run .`；退出码非 0 即失败。
