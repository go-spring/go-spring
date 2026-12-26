# starter-gateway Example

演示 starter-gateway 的 API 网关代理与过滤器。

## 功能验证

- **反向代理**：将请求转发到后端 upstream 服务
- **请求过滤器**：`addRequestHeader` 过滤器注入 `X-From` 头
- **Lua 过滤器**：`admin` 路由先跑 `scripts/guard.lua`，请求不带 `X-Token: sesame` 就被拒绝
- **端到端验证**：启动内嵌 backend，验证代理 + 过滤全链路

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/experimental/starter-gateway/examples/basic
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i http://127.0.0.1:9440/api/echo
# -> HTTP/1.1 200 OK
# -> echo: /api/echo, from: go-spring-gateway
```

验证完成后 `Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。
