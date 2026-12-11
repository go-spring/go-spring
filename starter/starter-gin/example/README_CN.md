# starter-gin 示例

两个配置实例，各自由 `driver` 键指定的 `Driver` bean 装配。starter 不挂路由，路由由 driver 挂：
`apiDriver` 在标准装配上追加路由，`adminDriver` 用自己的引擎和 `http.Server` 替换整个装配。

## 功能

- **多实例**：`spring.gin.api` 在 :8001，`spring.gin.admin` 在 :8002
- **Driver（追加）**：`apiDriver` 嵌入 `DefaultDriver`，在 `Server.Engine()` 上挂路由
- **Driver（替换）**：`adminDriver` 自己构建引擎，通过 `StarterGin.NewServer(...)` 返回
- **路由**：`/echo/:name` 路径参数 + JSON 响应，`/greet` 查询参数 + JSON 响应
- **中间件**：api 实例上应用自己的 `X-App` 响应头

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/example
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://localhost:8001/echo/gin
# -> {"message":"Hello, gin"}

curl 'http://localhost:8001/greet?name=world'
# -> {"message":"Hi, world"}

curl http://localhost:8002/health
# -> ok
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自测完成；退出码 0 表示通过。
