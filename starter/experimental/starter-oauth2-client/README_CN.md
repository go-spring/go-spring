# starter-oauth2-client（OAuth2 客户端）

把 Go-Spring 应用变成 OAuth2 客户端。模型与 Spring Security OAuth2 一致,分两张表:

- **provider**(`spring.security.oauth2.client.provider.<id>`)——一个授权服务器是什么、端点在哪。
  给一个 `issuer-uri` 就走 OIDC 发现,端点只解析一次。
- **registration**(`spring.security.oauth2.client.registration.<id>`)——本应用在某个 provider
  处的身份。一个 registration 一个 `*Client` bean,**grant 是 `Client` 上的方法,不是
  client 的种类**。

配置即开关,只导入包而不配置不会装配任何东西。

## 功能特性

- **应用自身身份**(client_credentials):`Token()` / `HTTPClient()` / `Transport(next)`。进程内
  单份缓存 token,惰性获取、到期自动刷新;`HTTPClient()` 给每个请求附 Bearer 头。
- **用户委托身份**(每个用户各自一份;client 自身不存,可选的登录流把它放在会话里):
  - `BeginAuthorization()` 发起 authorization_code,PKCE(S256)与 state 由构造保证,
    不能手拼出一个没有 verifier 的授权 URL;`Exchange()` 兑换,`Refresh()` 续期。
  - `DeviceAuth()` / `DeviceAccessToken()` 走设备授权 grant(RFC 8628)。
- **登录流("用 X 登录")**:注册表设 `login-path` 即启用——`*LoginHandler` 提供登录路径与回调,
  用户身份经 provider 的 UserInfo 端点读取并存入会话(`cloud/experimental/session`);`Middleware(true)`
  保护页面,未登录重定向到登录路径并在登录后回到原页;token 到期自动用 refresh 续;`Logout` 登出。
- **公共客户端**:`client-secret` 留空即公共客户端(SPA、原生应用、CLI):没有应用 token 源,
  authorization_code 强制走 PKCE。
- **端点统一受治理**:provider 的 token / device 端点调用走 resilience executor(熔断、超时、
  访问日志),label 为 `oauth2-provider:<provider-id>`;业务请求的 label 为
  `oauth2:<registration-id>`,支持 `timeout` / `retry.*` 静态基线。
- **认证层可组合**:`Transport(next)` 只负责"加 token",可以套在调用方自己装配的 transport 上
  (服务发现路由、自定义 TLS);`*http.Client` 只是便利封装。`starter-http/client` 的路由用
  `spring.http-client.<name>.oauth2=<registration-id>` 引用一个 registration,即得到带服务发现 +
  负载均衡 + OAuth2 认证的调用。
- **标准接缝**:`*Client` 同时导出为 `oauth2.TokenSource`,可直接喂给 gRPC 的 oauth2
  credentials 等任何吃这个标准接口的组件。
- **全链路 trace**:出站 HTTP 经 `otelhttp`(无 starter-otel 时为空操作)。

## 快速开始

```properties
# 一个 provider,两个 registration
spring.security.oauth2.client.provider.corp.issuer-uri=https://auth.examples/basic/.com
spring.security.oauth2.client.provider.corp.tls.ca-file=/etc/corp/ca.pem

spring.security.oauth2.client.registration.downstream.provider=corp
spring.security.oauth2.client.registration.downstream.client-id=demo-client
spring.security.oauth2.client.registration.downstream.client-secret=demo-secret
spring.security.oauth2.client.registration.downstream.scopes=read,write
spring.security.oauth2.client.registration.downstream.timeout=5s

spring.security.oauth2.client.registration.login.provider=corp
spring.security.oauth2.client.registration.login.client-id=web-client
spring.security.oauth2.client.registration.login.redirect-uri=https://app.examples/basic/.com/callback
```

```go
import (
    StarterOAuth2Client "go-spring.org/starter-oauth2-client"
    "golang.org/x/oauth2"
)

// 两种注入方式:具体类型,或标准接口
type Service struct {
    Downstream *StarterOAuth2Client.Client `autowire:"downstream"`
    Tokens     oauth2.TokenSource          `autowire:"downstream"`
    Login      *StarterOAuth2Client.Client `autowire:"login"`
}

// 服务间调用
resp, _ := s.Downstream.HTTPClient().Get("https://api.examples/basic/.com/orders")

// 用户登录流
auth, _ := s.Login.BeginAuthorization()      // 带 PKCE + state 的跳转 URL
// ... 把 auth.State / auth.Verifier 存进 session,302 到 auth.URL
// ... 回调里 auth.MatchesState(r.URL.Query().Get("state"))
tok, _ := s.Login.Exchange(ctx, auth, code)  // token 归调用方按用户保存
```

## 配置项

### provider:`spring.security.oauth2.client.provider.<id>.*`

| 属性 | 默认值 | 说明 |
| --- | --- | --- |
| `issuer-uri` | — | 签发方标识;经发现文档(OIDC,其次 RFC 8414)解析端点,并校验文档 `issuer` |
| `authorization-uri` | — | 授权端点;显式配置优先于发现结果 |
| `token-uri` | — | token 端点;与 `issuer-uri` 至少配一个 |
| `device-auth-uri` | — | 设备授权端点 |
| `discovery-timeout` | `10s` | 启动期发现文档拉取超时 |
| `tls.*` | 关 | 访问端点时的证书设置(`ca-file`、`server-name`、`insecure-skip-verify`) |

### registration:`spring.security.oauth2.client.registration.<id>.*`

| 属性 | 默认值 | 说明 |
| --- | --- | --- |
| `provider` | — | 引用的 provider id(必填) |
| `client-id` | — | 客户端标识(必填) |
| `client-secret` | — | 空 = 公共客户端 |
| `client-auth-method` | `auto` | `auto` / `basic` / `post` / `none` |
| `scopes` | — | 每个 grant 默认申请的 scope |
| `redirect-uri` | — | authorization_code 的回调地址 |
| `login-path` | — | 非空即启用登录流:此路径发起登录,`redirect-uri` 的路径作回调 |
| `default-target-url` | `/` | 登录后没有回跳地址时的落点 |
| `tls.*` | 关 | 业务请求(客户端的 `HTTPClient()` 发出的那些)的证书设置(`ca-file`、`server-name`、`insecure-skip-verify`);provider 的端点用 provider 自己的 `tls.*` |
| `token-params.<k>` | — | 每次 token 请求附带的额外参数(Auth0 `audience`、Azure `resource`) |
| `timeout` / `connect-timeout` / `retry.*` | — | 业务请求的静态超时/重试基线,推送的治理规则优先 |

### 登录:`spring.security.oauth2.client.login.*`(默认会话管理器,`OnMissingBean` 可被应用自己的 `*session.Manager` 取代)

| 属性 | 默认值 | 说明 |
| --- | --- | --- |
| `cookie-name` | `SESSION` | 会话 cookie 名 |
| `idle-timeout` | `30m` | 会话空闲过期(滑动续期) |
| `secure` | `false` | 仅 HTTPS 发送 cookie;生产应开 |
| `same-site` | `lax` | `lax` / `strict` / `none`(`none` 需 `secure`) |

## 使用方式

```bash
cd examples/basic/
./check.sh
```

## 许可证

Apache License 2.0

## 设计说明

* **provider 与 registration 分离。** N 个 client_id 打同一个 IdP 是常态,端点信息只写一次;
  发现只做一次。多一个 `provider=` 间接键,换来"换 IdP 改一行"。
* **以 registration 为 bean,grant 是方法。** 不再按 grant 切前缀、切 bean 形状;一个身份,
  四种用法。
* **"谁的 token"由调用方持有。** 应用自身的 token 进程内缓存;用户的 token 属于 session /
  每用户存储,client 只负责发起与兑换——授权服务器那边的用户库同理不由框架持有。
* **token 端点也受治理。** 库从 context 里拿到的就是受治理的 client,token 换取不再绕过
  熔断与访问日志。
