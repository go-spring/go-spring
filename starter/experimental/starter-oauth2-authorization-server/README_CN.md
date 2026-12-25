# starter-oauth2-authorization-server（OAuth2 授权服务器）

把 Go-Spring 应用变成 OAuth2 授权服务器。与客户端（`starter-oauth2-client`）和
资源服务器（`starter-oauth2-resourceserver`）构成完整的 OAuth2 三角色体系。

本 starter 是 **Contributor** 形态：不开监听端口，按
`spring.security.oauth2.authorizationserver.enabled=true` 显式开启，应用注入
`*AuthServer` 后把 `Handler()` 挂在自己的 HTTP server 下（如 `/oauth2`）。导入即
inert，不显式开启不会装配任何 bean。

## 功能特性

- **六条标准端点**：
  - `GET /.well-known/oauth-authorization-server`（RFC 8414 元数据，供 client 与 resourceserver 自动发现）
  - `GET /authorize`（RFC 6749 §4.1 + RFC 7636 PKCE，公共客户端强制 PKCE）
  - `POST /token`（`authorization_code`、`client_credentials`、`refresh_token` 轮换）
  - `GET /jwks`（RFC 7517 公钥集；HMAC 签名时返回空集合）
  - `POST /introspect`（RFC 7662 令牌内省，仅机密客户端可调用，识别已撤销令牌）
  - `POST /revoke`（RFC 7009 令牌撤销，支持刷新令牌与访问令牌 `jti`，不泄漏归属信息）
- **签名算法**：HS256/384/512（共享密钥）或 RS*/PS*/ES*（RSA/ECDSA PEM 私钥，自动发布对应 JWKS），密钥来源零个或多个在启动期 fail-fast。
- **四道容器接缝**（全部通过 DI 替换或接入，无可变全局状态）：
  - `ClientRegistry`（默认 `ConfigClientRegistry`，`OnMissingBean` 可替换为数据库等动态来源）
  - `AuthorizationStore`（默认内存 `MemoryStore`，`OnMissingBean` 可替换为 Redis / SQL 支持多节点）
  - `ResourceOwnerAuthenticator`（可空注入，接入应用自己的登录/会话；未注册时 `/authorize` 返回 503）
  - `TokenCustomizer`（可空注入，签发前增改自定义声明，如 `aud` / `tenant`）

## 快速开始

```properties
spring.security.oauth2.authorizationserver.enabled=true
spring.security.oauth2.authorizationserver.issuer=https://auth.examples/basic/wiring_test.go.com/oauth2
spring.security.oauth2.authorizationserver.secret=example-shared-secret

spring.security.oauth2.authorizationserver.clients.spa.public=true
spring.security.oauth2.authorizationserver.clients.spa.redirect-uris=https://app.examples/basic/wiring_test.go.com/callback
spring.security.oauth2.authorizationserver.clients.spa.scopes=read,write

spring.security.oauth2.authorizationserver.clients.svc.secret=svc-secret
spring.security.oauth2.authorizationserver.clients.svc.grant-types=client_credentials
```

```go
import (
    "net/http"

    "go-spring.org/spring/gs"
    StarterOAuth2AuthorizationServer "go-spring.org/starter-oauth2-authorization-server"
)

func init() {
    // 可选：接入用户登录态，使 authorization_code 生效
    gs.Provide(func() StarterOAuth2AuthorizationServer.ResourceOwnerAuthenticator {
        return StarterOAuth2AuthorizationServer.ResourceOwnerAuthenticatorFunc(
            func(r *http.Request) (string, []string, bool) {
                return "alice", []string{"admin"}, true
            },
        )
    }).Name("app.owner")

    // 挂载到应用现有的 HTTP server
    gs.Provide(func(as *StarterOAuth2AuthorizationServer.AuthServer) *gs.HttpServeMux {
        mux := http.NewServeMux()
        mux.Handle("/oauth2/", http.StripPrefix("/oauth2", as.Handler()))
        return &gs.HttpServeMux{Handler: mux}
    })
}
```

## 配置项

配置键：`spring.security.oauth2.authorizationserver.*`

| 属性 | 默认值 | 说明 |
| --- | --- | --- |
| `enabled` | `false` | 显式启用开关（必须设为 `true` 才装配） |
| `issuer` | — | 令牌 `iss` 声明及 RFC 8414 元数据的基址；为空时不发布元数据端点 |
| `algorithm` | 按密钥默认 | 钉死签名算法（HS*/RS*/PS*/ES*）；与密钥来源不符时启动失败 |
| `secret` | — | HMAC 共享签名密钥（与 `private-key` / `private-key-file` 互斥） |
| `private-key` / `private-key-file` | — | RSA/ECDSA PEM 私钥（内联或文件路径，三选一） |
| `key-id` | `default` | JWT header 的 `kid` 与 JWKS 公钥 ID |
| `access-token-ttl` | `1h` | 访问令牌有效期 |
| `refresh-token-ttl` | `24h` | 刷新令牌有效期 |
| `code-ttl` | `1m` | 授权码有效期 |
| `clients.<id>.secret` | — | 机密客户端密钥（`public=false` 时必填） |
| `clients.<id>.public` | `false` | 公共客户端标记（强制 PKCE） |
| `clients.<id>.redirect-uris` | — | 精确匹配的回调地址白名单（允许 `authorization_code` 时必填） |
| `clients.<id>.scopes` | 空（不限） | 客户端允许申请的 scope 白名单 |
| `clients.<id>.grant-types` | 空（全支持） | 允许的 grant 列表（`authorization_code` / `client_credentials` / `refresh_token`） |

## 使用方式

运行自断言示例（内置 `starter-oauth2-resourceserver` 端到端互验）：

```bash
cd examples/basic/wiring_test.go
./check.sh
```

## 许可证

Apache License 2.0

## 设计说明

* **Contributor，不开端口。** 授权端点与应用自己的路由、登录态共享同一个 HTTP server 和中间件链。
* **引擎自研，扩展靠接缝。** 不内置用户库，也不绑定存储后端：`ClientRegistry` 与 `AuthorizationStore` 走 `OnMissingBean` 让持久化后端无缝替换；`ResourceOwnerAuthenticator` 与 `TokenCustomizer` 走可空注入，零样板。
* **配置与元数据对齐。** `issuer` 即对外挂载基址，`/.well-known/oauth-authorization-server` 自动推导出五条端点 URL，外部的 `starter-oauth2-client` 与 `starter-oauth2-resourceserver` 配一个 `issuer-uri` 即可自动发现。
