# starter-oauth2-client basic 示例

OAuth2 客户端的最小用法：一个 provider（OIDC 发现）和两个 registration——机机调用的
机密客户端（`client_credentials`）和走授权码 + PKCE 的公共客户端。示例在进程内自带一个
可发现的假授权服务器（:9401）和一个受保护资源（:9402），因此不需要外部身份 provider。

其他主题见兄弟示例：`../governance`（超时/重试与熔断热更新）、`../observability`
（trace 导出、指标与 actuator 探针）。

## 功能特性

- **client_credentials**：`HTTPClient()` 首次请求自动取 token、缓存、附 Bearer 头
- **标准接缝**：同一个 bean 以 `oauth2.TokenSource` 注入，带 `Peek`/`Valid`/`Expiry` 观察句柄
- **可组合认证层**：`Transport(next)` 套在自定义 transport 上
- **authorization_code + PKCE**：公共客户端 `BeginAuthorization` → 回调校验 state → `Exchange` → `Refresh`

## 手动验证

终端 1，启动服务：

```bash
cd starter/experimental/starter-oauth2-client/examples/basic
go run . -manual
```

终端 2，执行验证命令：

```bash
# 受保护资源（需要先从 :9401 取 token）
curl -i http://127.0.0.1:9401/oauth/token -d 'grant_type=client_credentials' \
  -u demo-client:demo-secret -d audience=https://api.example.com
curl -i http://127.0.0.1:9402/api/hello -H 'Authorization: Bearer demo-access-token'
```

按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自检完成，退出码 0 即通过。
