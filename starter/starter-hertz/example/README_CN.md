# starter-hertz 示例

一个配置实例，由 `driver` 键指定的 `Driver` bean 装配。starter 不挂路由，路由由 driver 挂：
`apiDriver` 在标准装配上追加路由，挂在 `Server.Hertz()` 上。

## 功能

- **实例**：`spring.hertz.api` 在 :8003
- **Driver（追加）**：`apiDriver` 嵌入 `DefaultDriver`，在 `Server.Hertz()` 上挂路由
- **路由**：`/echo/:name` 路径参数 + JSON 响应，`/greet` 查询参数 + JSON 响应
- **中间件**：应用自己的 `X-App` 响应头

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/example
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://localhost:8003/echo/hertz
# -> {"message":"Hello, hertz"}

curl 'http://localhost:8003/greet?name=world'
# -> {"message":"Hi, world"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自测完成；退出码 0 表示通过。
