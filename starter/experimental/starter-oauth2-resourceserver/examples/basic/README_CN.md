# starter-oauth2-resourceserver 示例

演示一个用 JWT Bearer 认证保护端点的 OAuth2 资源服务器。示例在自己的进程里跑一个
假的授权服务器（发现文档 + JWKS，可轮换密钥），因此不需要外部身份 provider。

## 功能特性

- **三种密钥来源**：`hmac`（共享密钥）、`remote`（`jwk-set-uri`）、`oidc`（`issuer-uri` 经发现解析）
- **不透明令牌**：`opaque` 条目经假 IdP 的 RFC 7662 内省端点确认身份；IdP 不背书的令牌返回 401
- **Token 认证**：不带 Bearer Token 的请求返回 401
- **无效 Token 拒绝**：密钥错误、audience 不符、issuer 不符的 Token 返回 401
- **防算法混淆**：拿公钥当 HMAC 密钥签的伪造 Token 返回 401
- **身份传播**：`/<entry>/me` 回显认证后的主体
- **密钥轮换**：签发方换 key 后，新 Token 首次请求即通过，无需重启

## 手动验证

终端 1，启动服务：

```bash
cd starter/experimental/starter-oauth2-resourceserver/examples/basic
go run . -manual
```

终端 2，执行验证命令：

```bash
# 无 Token -> 401
curl -i http://127.0.0.1:9090/hmac/me

# 带 Token -> 200
curl -i -H 'Authorization: Bearer <token>' http://127.0.0.1:9090/oidc/me
```

按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自检完成，退出码 0 即通过。
