# starter-goframe/http 示例

一个进程里跑两个 goframe HTTP 实例。每个实例由它的 `spring.goframe-http.<name>.driver`
键所指定的 `Driver` bean 装配，starter 本身不挂任何路由。

## 功能

- **两个实例**：`api` 在 `:8000`，`admin` 在 `:8010`，各自覆盖 `addr`、`name`、`driver` 三个配置键
- **两种 Driver 形态**：`apiDriver` 内嵌 `DefaultDriver`，在其上追加路由与中间件；
  `adminDriver` 替换标准装配，自己构建 `*ghttp.Server` 并经 `NewServer` 返回
- **Driver bean 注入**：每个 Driver 构造时注入一个 `greeter` bean，两个实例因此返回不同的词和
  标记——证明 `driver` 键选中了预期的 bean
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
