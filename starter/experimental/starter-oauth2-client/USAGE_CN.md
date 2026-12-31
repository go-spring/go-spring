# starter-oauth2-client 使用说明 — 参考手册

详细使用参考。概览见 [README.md](README.md)。所有行为声明均经 starter 源码核对
(`starter.go`、`config.go`、`provider.go`、`client.go`、`authcode.go`、`tokensource.go`)并锚定
可运行的 [examples/basic/](examples/basic/)。**协议语义见 [RFC 6749](https://datatracker.ietf.org/doc/html/rfc6749)
与 [x/oauth2 文档](https://pkg.go.dev/golang.org/x/oauth2)**——以下全部是 go-spring 增量:
绑定、bean、发现、治理接线。

**激活条件**:两张并列的表。`spring.security.oauth2.client.provider.<id>` 每条目一个 `*Provider`
bean;`spring.security.oauth2.client.registration.<id>` 每条目一个 `*Client` bean(导出为
`oauth2.TokenSource`)。前缀即实现名,没有 `backend` 判别器;表为空什么都不注册。

---

## 1. 完整工程示例

examples/basic/ 就是这个布局:进程内自带一个可发现的假授权服务器(:9401)和一个受保护资源
(:9402),零外部依赖:

```
examples/basic/
├── go.mod
├── main.go            # 应用:两个 registration + 自检
├── source.go          # 治理规则文件源(retry/breaker 热更新)
├── observability.go   # actuator / otel 自检
└── conf/
    ├── app.properties
    ├── timeoutretry.properties
    └── breaker.properties
```

**conf/app.properties**:

```properties
spring.security.oauth2.client.provider.corp.issuer-uri=http://127.0.0.1:9401

spring.security.oauth2.client.registration.downstream.provider=corp
spring.security.oauth2.client.registration.downstream.client-id=demo-client
spring.security.oauth2.client.registration.downstream.client-secret=demo-secret
spring.security.oauth2.client.registration.downstream.client-auth-method=basic
spring.security.oauth2.client.registration.downstream.scopes=read,write
spring.security.oauth2.client.registration.downstream.timeout=5s
spring.security.oauth2.client.registration.downstream.token-params.audience=https://api.examples/basic/.com

spring.security.oauth2.client.registration.login.provider=corp
spring.security.oauth2.client.registration.login.client-id=web-client
spring.security.oauth2.client.registration.login.redirect-uri=http://127.0.0.1:9402/callback
spring.security.oauth2.client.registration.login.scopes=openid,profile
```

**main.go**(与 examples/basic/ 同构):

```go
type Service struct {
    Downstream *StarterOAuth2Client.Client `autowire:"downstream"`
    Tokens     oauth2.TokenSource          `autowire:"downstream"` // 标准接口,同一个 bean
    Login      *StarterOAuth2Client.Client `autowire:"login"`
}

svr := gs.Provide(&Service{}).As[gs.Rooter]()
smoke.Run(func() { runTest(svr.Interface().(*Service)) }, "...")
```

**验证**:`bash examples/basic/check.sh`(需要 docker:otel profile 起 Jaeger 跑第二遍)。

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-oauth2-client
  ├─ gs.Module(OnProperty("...client.provider"))     绑定期 Validate;构造期 discovery
  │     └─ 每个 <id>:Provide(newProvider).Name(<id>).Destroy   bean: *Provider
  └─ gs.Module(OnProperty("...client.registration"))
        └─ 每个 <id>:Provide(newClient).Name(<id>).Destroy.As[oauth2.TokenSource]()
                    └─ provider 参数按条目的 provider 键按名注入(找不到即启动失败)
gs.Run()
  ├─ 配置绑定:provider 至少有 issuer-uri 或 token-uri;registration 的 provider/client-id 必填
  ├─ bean 构造:Provider 解析端点(issuer-uri → discovery);Client 装配 transport
  │     (此时不取 token——惰性,首个请求才打 token 端点)
  ├─ 请求期:Token() 首次取、之后缓存;到期自动刷新
  └─ 停机:Destroy 释放两处 resilience executor
```

### 2.2 两个 label

| 调用 | executor label | 来源 |
|------|---------------|------|
| 打 provider 的 token / device 端点 | `oauth2-provider:<provider-id>` | 所有指向该 provider 的 registration 共用 |
| registration 的业务请求(`HTTPClient()` 产出的 client) | `oauth2:<registration-id>` | 条目的 `timeout` / `retry.*` 作静态基线 |

治理规则文档按这两个 label 配。推送规则永远压过静态基线。

### 2.3 一次 client_credentials 请求,逐层走读

`s.Downstream.HTTPClient().Get(url)`:

1. `oauth2.Transport`:缓存 token 有效则直接用;否则经 provider 的受治理 client POST
   token 端点(`client-auth-method` 决定凭据放 Basic 头还是 body;`token-params` 并入 body),
   缓存结果。
2. 请求带上 `Authorization: Bearer <token>`。
3. `resilience.NewRoundTripper` 按 `oauth2:<registration>` 的策略执行:超时、熔断、重试,
   每次调用一行访问日志 + span + 指标。
4. `otelhttp` 发 client span(无 starter-otel 为空操作)。

### 2.4 一次 authorization_code 流程

1. `auth := c.BeginAuthorization()`——生成 state 与 verifier,URL 带 `code_challenge`(S256)。
   scopes 不传则用 registration 默认。
2. 把 `auth` 存在用户侧(session),302 到 `auth.URL`。
3. 回调:`auth.MatchesState(state)`(常量时间比较)不过就丢弃。
4. `tok := c.Exchange(ctx, auth, code)`——带 `code_verifier`,code 单次有效。
5. `tok` 归调用方按用户保存;过期后 `c.Refresh(ctx, tok.RefreshToken)` 换新的一对。

---

## 3. 逐 key 行为参考

### 3.1 provider(6 组 key)

| Key | 类型 | 默认 | 行为/联动 | 配错的后果 |
|-----|------|------|----------|-----------|
| `issuer-uri` | string | — | 启动期读发现文档(OIDC → RFC 8414),填空缺端点;校验文档 `issuer` | 拉不到/不符 → **启动失败** |
| `authorization-uri` | string | — | 显式授权端点,优先于发现 | — |
| `token-uri` | string | — | 显式 token 端点;与 issuer-uri 至少一个;发现后仍为空 → 启动失败 | 首个请求才暴露 URL 错 |
| `device-auth-uri` | string | — | 设备授权端点 | 缺失时 `DeviceAuth` 报错 |
| `discovery-timeout` | duration | `10s` | 发现文档拉取超时 | — |
| `tls.*` | — | 关 | 访问端点的 TLS(`ca-file`、`server-name`、`insecure-skip-verify`) | 私有 CA 不配 → 发现失败 |

### 3.2 registration

| Key | 类型 | 默认 | 行为/联动 | 配错的后果 |
|-----|------|------|----------|-----------|
| `provider` | string | — | 引用的 provider bean 名 | **绑定期报错**;bean 不存在 → 启动失败 |
| `client-id` | string | — | 客户端标识 | **绑定期报错** |
| `client-secret` | string | — | 空 = 公共客户端 | 误填到公共客户端 → IdP 拒绝 |
| `client-auth-method` | string | `auto` | `auto`(探测并缓存)/`basic`/`post`/`none`;无 secret 时恒为 none | IdP 要求与配置不符 → 取 token 401 |
| `scopes` | []string | — | 每个 grant 的默认 scope | 被 IdP 拒绝 → 首次请求报错 |
| `redirect-uri` | string | — | authorization_code 回调 | 未配 → `BeginAuthorization` 报错 |
| `token-params.<k>` | map | — | 每次 token 请求的额外参数;`Refresh` 不带 | 参数错 → token 端点报错 |
| `tls.*` | block | 关 | 业务请求(`HTTPClient()` 发出的那些)的证书设置(`enabled`、`ca-file`、`server-name`、`insecure-skip-verify`);provider 的端点用 provider 自己的 `tls.*` | 私有 CA 签发的资源服务器,没配 `tls.enabled=true` + `tls.ca-file` → 第一次业务调用握手失败 |
| `timeout` | duration | 0 | 业务请求整通调用的 wall-clock 上限(executor 入口处一个 deadline) | 0 = 只受调用方 ctx 约束 |
| `connect-timeout` / `retry.max-retries` / `retry.backoff` 等 | — | 保守底线 | 静态基线,推送规则优先 | — |

### 3.3 client-auth-method 与公共客户端

| 有 secret? | 配置 | 实际发送 |
|---|---|---|
| 有 | `auto` | 首次探测:先 Basic 头,4xx 再换 body,结果缓存 |
| 有 | `basic` | Basic 头 |
| 有 | `post` | body 参数 |
| 有 | `none` | 只发 client_id(等于自降为公共客户端) |
| 无 | 任意 | 只发 client_id;无应用 token 源 |

---

## 4. 验证与故障演练

```bash
bash examples/basic/check.sh    # 断言:client_credentials、TokenSource 缓存、可组合 Transport、
                          # 公共客户端 PKCE+Exchange+Refresh、retry 恢复、actuator/metrics
cd examples/basic/ && go test ./  # 装配校验
```

演练:

- **换 IdP**:只改 provider 的 `issuer-uri`,两个 registration 不动。
- **公共客户端无 token 源**:`s.Login.Token()` 返回 "public client" 错误;`Transport(next)`
  返回一个拒绝一切请求的 transport——不会静默发未认证请求。
- **熔断**:`breaker.properties` 里 `services[0].service=oauth2:downstream`,错误率超阈值后
  业务请求快速失败;token 端点有自己的 breaker(`oauth2-provider:corp`)。
- **治理热切换**:运行中改 `timeoutretry.properties` 的 `max-retries`,下一次调用即生效。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动报 `provider ...: one of issuer-uri or token-uri is required` | provider 两者都没配 | 补一个 |
| 启动报 `issuer ... publishes no discovery document` | issuer 挂了 / URL 错 / TLS | 修 `issuer-uri`;私有 CA 配 `tls.ca-file` |
| 启动报 `discovery document ... advertises issuer` | issuer-uri 与文档不一致 | 以文档的 `issuer` 为准 |
| 启动报找不到 provider bean | registration 的 `provider` 拼错 | 对齐 provider 表的 key |
| `BeginAuthorization` 报 `needs the registration's redirect-uri` | 公共客户端没配回调 | 配 `redirect-uri` |
| `Token()` 报 `public client` | registration 没有 secret | 这是设计:公共客户端没有应用 token 源 |
| 取 token 401 | `client-auth-method` 与 IdP 不符 | 试 `basic`;检查 secret |
| token 永不刷新 | IdP 不返回 `expires_in` | IdP 侧修(始终下发) |
| 业务调用不重试 | 用的是自己拼的 transport | 用 `HTTPClient()` 或 `Transport(next)` |
| 无 span | 未引入 starter-otel | 加上 |

---

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key | provider 5 + `tls.*`;registration 6 + `timeout`/`retry.*` + `tls.*` |
| 必填 | provider:issuer-uri 或 token-uri;registration:provider、client-id |
| quickstart 前置外部依赖 | 0(otel profile 另需 docker) |
| "注意/坑"条数 | 4 |

设计裁决(已定):

- **provider/registration 分离、grant 是方法**(2026-12-14):取代按 grant 切前缀的旧形状
  (`spring.oauth2.client` / `spring.oauth2.authcode.instances`),那是返工来源。
- **token 端点也走 resilience**(2026-12-14):旧实现里换取绕过治理,现已关闭。
- **用户 token 不由 client 持有**:登录流 handler 与每用户 TokenStore 是后续工作,依赖本轮定型。

登记的缺口(未关闭):

- `Refresh` / `DeviceAuth` 不带 `token-params`(x/oauth2 的刷新路径不收 option);需要时
  自行 POST。
- OIDC `id_token` 未单独暴露(x/oauth2 的 `Exchange` 不返回它);登录流落地时一起补。
- examples/basic/ 第二遍(otel profile)需要 docker 起 Jaeger。
