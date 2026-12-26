# starter-oauth2-resourceserver（OAuth2 资源服务器）

把 Go-Spring 应用变成 OAuth2 资源服务器：校验请求携带的 JWT Bearer
Token，并把结果挂到框架中立的 `security.TokenValidator` 抽象
（`go-spring.org/cloud/security`）上。

两张表,每个条目一个 `security.TokenValidator` bean(以条目名命名)——前缀即实现名,没有
`backend` 判别器;配置即开关,只导入包而不配置不会装配任何东西:

- `spring.security.oauth2.resourceserver.jwt.<name>`:自包含的 JWT,本地校验。
- `spring.security.oauth2.resourceserver.opaque-token.<name>`:不透明令牌,每次请求回到
  授权服务器的 RFC 7662 内省端点确认。

令牌用哪种格式是授权服务器的决定,不是资源服务器的;一个应用可以两张表并存,按路由选
不同的 validator。

本 starter 是仓库里唯一的 JWT 校验实现,取代了此前的
`starter-oauth2-resource-server` 与 `starter-security-jwt` 两个高度重叠的模块。

## 功能特性

- **JWT 签名校验**：RS256/RS384/RS512、ES256/ES384/ES512、PS256/PS384/PS512
  与 HS256/HS384/HS512，基于 `golang-jwt/jwt/v5`。
- **标准声明校验**：`exp`/`nbf`（支持时钟偏移容忍），以及配置后的
  `iss`/`aud`。
- **四种密钥来源**（每个实例必须且只能配置一种，否则启动失败）：
  - `issuer-uri`：启动期读取签发方的发现文档
    （OIDC `/.well-known/openid-configuration`，其次 RFC 8414
    `/.well-known/oauth-authorization-server`）定位 JWKS 端点，并校验文档里的
    `issuer` 与配置一致；同时作为期望的 `iss`。
  - `jwk-set-uri`：直接给 JWKS 端点，适合不发布发现文档的签发方。
  - `public-key` / `public-key-file`：静态 RSA/ECDSA PEM 公钥。
  - `secret`：共享 HMAC 密钥。
- **惰性加载远端密钥**：对 `jwk-set-uri`，JWKS 在第一次校验时才拉取，因此本进程内的
  JWKS 端点也不会在启动期死锁；`issuer-uri` 则要求签发方在构造期已在服务，因为它的
  发现文档在构造期读取。密钥按 `jwks-refresh` 刷新，遇到未知 `kid` 立即重拉（每秒至多一次）
  以吸收密钥轮换。
- **防算法混淆**：非对称密钥来源永不接受 HMAC；可用 `algorithm` 钉死单一算法。
- **权限映射**：`scope`、`roles` 声明（字符串或数组）展平进
  `Authentication.Authorities`，供 `security.Authorize` /
  `security.Require` 使用。
- **不透明令牌（RFC 7662）**：`introspection-uri` + `client-id`/`client-secret`,
  `aud` 校验,可选的正面结果缓存(`cache-ttl`,默认 0 即每次都问,撤销即时生效);内省端点
  在启动期不联系,授权服务器短暂不可用不影响资源服务器启动。

## 快速开始

```properties
spring.security.oauth2.resourceserver.jwt.api.issuer-uri=https://auth.examples/basic/.com
spring.security.oauth2.resourceserver.jwt.api.audiences=orders-api
```

```go
import (
    "go-spring.org/cloud/security"
    "go-spring.org/spring/gs"

    _ "go-spring.org/starter-oauth2-resourceserver"
)

func init() {
    gs.Provide(func(v security.TokenValidator) *gs.HttpServeMux {
        mux := http.NewServeMux()
        mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
            a, _ := security.FromContext(r.Context())
            fmt.Fprintf(w, "hello %s", a.Principal.Subject)
        })
        return &gs.HttpServeMux{
            // required=true：无 token 则 401；false 则放行，交给方法级守卫裁决
            Handler: StarterHTTPServer.Authenticate(v, true)(mux),
        }
    }, gs.TagArg("api"))
}
```

## 配置项

配置键：`spring.security.oauth2.resourceserver.jwt.<name>.*`

| 属性 | 默认值 | 说明 |
| --- | --- | --- |
| `issuer-uri` | — | 签发方标识；经发现文档解析出 JWKS 端点，同时作为期望的 `iss` |
| `jwk-set-uri` | — | JWKS 端点，不经发现文档 |
| `issuer` | — | 覆盖期望的 `iss` 声明 |
| `public-key` / `public-key-file` | — | 静态 RSA/ECDSA 公钥（PEM） |
| `secret` | — | 共享 HMAC 密钥 |
| `audiences` | — | 可接受的 `aud` 值（命中任一即可） |
| `algorithm` | 兼容集合 | 钉死单一签名算法 |
| `jwks-refresh` | `15m` | JWKS 缓存刷新间隔 |
| `jwks-timeout` | `10s` | 发现文档/JWKS 拉取超时 |
| `scope-claim` / `roles-claim` | `scope` / `roles` | 映射为权限的声明名 |
| `leeway` | `0` | `exp`/`nbf`/`iat` 的时钟偏移容忍 |
| `tls.*` | 关 | 拉取发现文档/JWKS 时的证书设置（`ca-file`、`server-name`、`insecure-skip-verify`） |

不透明令牌：`spring.security.oauth2.resourceserver.opaque-token.<name>.*`

| 属性 | 默认值 | 说明 |
| --- | --- | --- |
| `introspection-uri` | — | RFC 7662 内省端点（必填） |
| `client-id` | — | 资源服务器在内省端点上的客户端身份（必填） |
| `client-secret` | — | 客户端密钥;空 = 只发 `client_id` |
| `client-auth-method` | `basic` | `basic` / `post` / `none` |
| `audiences` | — | 可接受的 `aud` 值（命中任一即可） |
| `subject-claim` / `scope-claim` / `roles-claim` | `sub` / `scope` / `roles` | 映射为身份与权限的字段名 |
| `cache-ttl` | `0` | 正面内省结果的缓存时长;0 = 每次都问。负面结果永不缓存 |
| `timeout` | `3s` | 每次内省的超时（在请求路径上） |
| `tls.*` | 关 | 调用内省端点时的证书设置 |

没有 `required` 一类的旋钮：无 token 时是 401 还是放行，属于组合它的中间件
（`Authenticate(v, required)`），不属于校验器。

## 使用方式

运行示例：

```bash
cd examples/basic/
./check.sh
```

## 许可证

Apache License 2.0

## 设计说明

* **只提供校验器，不提供中间件栈。** 本 starter 只贡献一个 `security.TokenValidator`；401 还是放行、以及权限检查，都由 `starter-http/server` 的 `Authenticate`/`Authorize` 决定，由你在自己的 mux 上组合。
* **发现是急式的，密钥是惰性的。** `issuer-uri` 的发现文档在 bean 构造期读取——issuer 写错会在启动时暴露，而不是变成线上排查 401；JWKS 本身在第一次用到时才拉，签发方短暂不可用不会拖垮启动，`jwk-set-uri` 指回本进程也不会死锁；`issuer-uri` 仍要求签发方在构造期已在服务，因为发现文档那时就要读。
* **密钥轮换无需重启。** 密钥按 `jwks-refresh` 缓存；遇到未知 `kid` 立即重拉一次（每秒至多一次），刷新失败时继续用缓存密钥兜底并打 Warn，因此 IdP 短暂抖动不会变成拒绝尖峰。
* **一份实现。** JWT 校验只有这一个 owner；"只配一个共享密钥、不做 OAuth2"同样是它的 `secret` 来源，不再另起 starter。
