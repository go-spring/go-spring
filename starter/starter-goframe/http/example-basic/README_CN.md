# starter-goframe/http 示例

一个进程里跑两个 goframe HTTP 实例，由一个 `RegisterFunc` bean 服务。starter 构建
`*ghttp.Server` 并拥有监听；这个 bean 拿到实例名，在 `Server.HTTP()` 上挂该实例的路由与中间件。
因为同一个 bean 服务两个条目，两个条目都不需要 `register-func` 键。

## 功能

- **两个实例**：`api` 在 `:8000`，`admin` 在 `:8010`，各自有自己的 `addr` 与 `name`
- **一个 `RegisterFunc`、按名派发**：bean 按传入的名字分支，给每个实例挂不同的路由集
- **应用中间件**：`ghttp.MiddlewareHandlerResponse` 把类型化 handler 包装成
  `{code,message,data}` 信封；另一个中间件写入 `X-Server-Name` 和 `X-Server-Tag`
- **类型化 handler**：`GET /greet?name=Go-Spring` 返回信封
  `{"code":0,"message":"OK","data":{"message":"Hello, Go-Spring!"}}`
- **错误路径**：admin 实例的 `GET /error` 写入状态码 `418` 和自己 JSON 响应体；
  `MiddlewareHandlerResponse` 不覆盖已有的响应缓冲
- **优雅停机**：`gs.RunSmoke` 返回后，示例会拨号两个端口，端口未关闭则失败

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-goframe/http/example-basic
go run . -manual
```

终端 2：
```bash
curl http://127.0.0.1:8000/hello
# -> Hello World!

curl -i http://127.0.0.1:8000/greet?name=Go-Spring
# -> {"code":0,"message":"OK","data":{"message":"Hello, Go-Spring!"}}

curl http://127.0.0.1:8010/hello
# -> Admin says hello!

curl -i http://127.0.0.1:8010/error
# -> HTTP/1.1 418 I'm a teapot ... {"code":1001,"message":"teapot"}
```

按 Ctrl+C 停止，示例随后检查两个监听端口均已关闭。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。不需要外部服务。
