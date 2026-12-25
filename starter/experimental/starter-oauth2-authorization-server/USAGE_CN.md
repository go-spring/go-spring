# starter-oauth2-authorization-server 使用说明 — 参考手册

详细使用参考。概览见 [README.md](README.md)。所有行为声明均经源码核对
（`starter.go`、`config.go`、`store.go`、`token.go`、`pkce.go`、`server.go`）并锚定
可运行的 [examples/basic/wiring_test.go/](examples/basic/wiring_test.go/)。**协议语义见 [RFC 6749](https://datatracker.ietf.org/doc/html/rfc6749)、
[RFC 7636](https://datatracker.ietf.org/doc/html/rfc7636)、[RFC 7662](https://datatracker.ietf.org/doc/html/rfc7662)、
[RFC 7009](https://datatracker.ietf.org/doc/html/rfc7009) 与 [RFC 8414](https://datatracker.ietf.org/doc/html/rfc8414)**——以下全部是
go-spring 增量：装配、接缝、校验纪律与运维排障。

**激活条件**：必须显式配置 `spring.security.oauth2.authorizationserver.enabled=true`
且恰好配置一种签名密钥（`secret` / `private-key` / `private-key-file` 三选一）。不满足
启用条件时不注册任何 bean。

---

## 1. 完整工程示例

examples/basic/wiring_test.go 同时承载授权服务器（`/oauth2/*`）与资源服务器（`/api/*`，由
`starter-oauth2-resourceserver` 提供校验器），无外部依赖：

```
examples/basic/wiring_test.go/
├── go.mod
├── main.go            # 注入 ResourceOwnerAuthenticator / TokenCustomizer，挂载 Handler()
├── wiring_test.go     # 毫秒级装配校验
└── conf/
    └── app.properties
```

运行冒烟：`bash examples/basic/wiring_test.go/check.sh`，依次验证：
1. 公共客户端 `authorization_code + PKCE (S256)` 签发访问令牌与刷新令牌。
2. `TokenCustomizer` 注入 `aud=orders-api`，`starter-oauth2-resourceserver` 校验并传播身份与权限。
3. `refresh_token` 轮换，重放旧刷新令牌被拒。
4. `client_credentials` 签发访问令牌（不含刷新令牌）。
5. `/introspect` 查活跃令牌 → `/revoke` 撤销 → `/introspect` 立即转为 `"active": false`。
6. PKCE 错误 verifier 被拒、`/jwks` 与 `/.well-known/oauth-authorization-server` 可用、CSRF 中间件生效。

---

## 2. 装配与四道接缝

```
import starter-oauth2-authorization-server
  ├─ [enabled & OnMissingBean[AuthorizationStore]] → Provide(NewMemoryStore).Name("oauth2-authorization-server.store")
  ├─ [enabled & OnMissingBean[ClientRegistry]]     → Provide(NewConfigClientRegistry).Name("oauth2-authorization-server.clients")
  └─ [enabled]                                     → Provide(NewAuthServer).Name("oauth2-authorization-server")
        ├─ clients:    ClientRegistry               (必填，默认 ConfigClientRegistry)
        ├─ store:      AuthorizationStore           (必填，默认 MemoryStore)
        ├─ owner:      ResourceOwnerAuthenticator   (可空 "?"，缺省则 /authorize 返回 503)
        └─ customizer: TokenCustomizer              (可空 "?"，缺省不改声明)
```

- **替换客户端注册表**：注册一个导出 `ClientRegistry` 的 bean，默认 `ConfigClientRegistry` 自动让步。
- **替换令牌存储（多节点必需）**：注册一个导出 `AuthorizationStore` 的 bean（Redis/SQL 实现 `SaveCode`/`ConsumeCode`/`SaveRefresh`/`ConsumeRefresh`/`LookupRefresh`/`DeleteRefresh`/`RevokeAccess`/`IsAccessRevoked`），默认 `MemoryStore` 自动让步。
- **接入用户登录态**：用构造函数返回 `ResourceOwnerAuthenticator`（函数适配器 `ResourceOwnerAuthenticatorFunc` 需包在构造函数里，不能直接传给 `gs.Provide`，因为 `gs.Provide` 把函数视作构造器）。
- **自定义声明**：同理，构造函数返回 `TokenCustomizer`（如 `TokenCustomizerFunc`），在签名前给 `claims` 添加 `aud`、租户 ID 等。

---

## 3. 端点与安全纪律

| 端点 | 方法 | 客户端认证 | 说明 |
| --- | --- | --- | --- |
| `/.well-known/oauth-authorization-server` | GET | 无 | `issuer` 非空时按 `{issuer}/{authorize,token,jwks,introspect,revoke}` 发布元数据；为空返回 404 |
| `/authorize` | GET | 无（查白名单） | 校验 `client_id` 与精确匹配 `redirect_uri`（防开放重定向）；公共客户端强制 PKCE |
| `/token` | POST | Basic 或 form | `authorization_code`（单次消费 + PKCE）、`client_credentials`（仅机密客户端）、`refresh_token`（轮换、可缩窄 scope） |
| `/jwks` | GET | 无 | 非对称私钥发布公钥 JWK（含 `kid`/`use`/`alg`）；HMAC 返回 `{"keys":[]}` |
| `/introspect` | POST | 仅机密客户端 | 查 JWT 签名/有效期/`IsAccessRevoked` 与 `LookupRefresh`；任何无效/过期/已撤销均返回 200 `{"active":false}` |
| `/revoke` | POST | 机密或公共客户端 | 仅撤销归属本 `client_id` 的 refresh token 或 access token `jti`；未知或他人令牌同样返回 200（RFC 7009 防探测） |

---

## 4. 排障表

| 症状 | 可能原因 | 处置 |
| --- | --- | --- |
| 启动报 `no signing key configured` / `multiple signing keys configured` | `secret`、`private-key`、`private-key-file` 不是恰好配一个 | 只保留一种签名密钥 |
| 启动报 `a confidential client requires a secret` | `clients.<id>` 未设 `public=true` 且 `secret` 为空 | 补 `secret` 或设 `public=true` |
| 启动报 `authorization_code clients require at least one redirect-uri` | 允许 `authorization_code` 却未配 `redirect-uris` | 补 `redirect-uris` 或把 `grant-types` 缩为 `client_credentials` |
| `/authorize` 返回 503 | 未注册 `ResourceOwnerAuthenticator` bean | 提供一个返回 `ResourceOwnerAuthenticator` 的构造器 bean |
| 传 `ResourceOwnerAuthenticatorFunc(...)` 给 `gs.Provide` 启动 panic | `gs.Provide` 把函数当作构造器而非实例 | 写成 `gs.Provide(func() ResourceOwnerAuthenticator { return ResourceOwnerAuthenticatorFunc(...) })` |
| 同进程内 resourceserver 配 `issuer-uri` 启动报 connection refused | `issuer-uri` 在启动期拉发现文档，此时本进程尚未监听 | 同进程演示改用共享 `secret` 或非对称私钥 + `jwk-set-uri`（惰性加载）；独立部署的外部资源服务器用 `issuer-uri` |
| 多节点部署时 code / refresh 间歇性 `invalid_grant` | 默认 `MemoryStore` 仅单节点 | 提供共享后端（Redis/SQL）的 `AuthorizationStore` bean |

---

## 5. 设计体检表

| 指标 | 数值 |
| --- | --- |
| 配置 key | server 9 + `enabled` + 每 client 5 |
| 必填 | `enabled=true` + 恰好一个签名密钥 |
| 外部依赖（quickstart） | 0 |
| 容器接缝 | 4（2 组 `OnMissingBean` 默认实现 + 2 组 `?` 可空扩展） |

范围边界（显式记录）：
- 支持 `authorization_code`（含 PKCE）、`client_credentials`、`refresh_token`，含 RFC 8414 元数据、RFC 7662 内省与 RFC 7009 撤销。
- 不含 device authorization server 端、DPoP、mTLS 客户端认证、用户库/登录页与 `/token` 端点防爆破限流（限流交入站治理或网关）。
