# starter-oauth2-authorization-server 示例

在单进程内完整演示授权服务器（`starter-oauth2-authorization-server`）与资源服务器
（`starter-oauth2-resourceserver`）端到端闭环：无外部依赖，内置自断言冒烟。

## 功能特性

- **容器接缝**：通过 bean 注册 `ResourceOwnerAuthenticator` 与 `TokenCustomizer`（加 `aud` 声明）
- **authorization_code + PKCE (S256)**：公共客户端拿码、换访问+刷新令牌，错误 verifier 被拒
- **资源服务器互验**：由 `starter-oauth2-resourceserver` 校验签发的 JWT，配合 `starter-http-server` 的 Authenticate / Authorize / CORS / CSRF 中间件链
- **refresh_token 轮换**：换新令牌后重放旧刷新令牌被拒
- **client_credentials**：机密客户端换访问令牌
- **内省与撤销**：`/oauth2/introspect` 查活跃令牌 → `/oauth2/revoke` 撤销 → 再次内省立即返回 `"active": false`
- **发现与 JWKS**：`/.well-known/oauth-authorization-server` 与 `/jwks`

## 手动验证

终端 1，启动服务：

```bash
cd starter/experimental/starter-oauth2-authorization-server/examples/basic
go run . -manual
```

终端 2，查看元数据与换取 client_credentials 令牌：

```bash
curl -s http://127.0.0.1:9090/oauth2/.well-known/oauth-authorization-server
curl -s http://127.0.0.1:9090/oauth2/token \
  -d 'grant_type=client_credentials&client_id=svc&client_secret=svc-secret&scope=read'
```

按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```
