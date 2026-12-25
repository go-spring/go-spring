# starter-gin Example

[English](README.md) | [中文](README_CN.md)

单实例，提供一份由 IDL 定义的 API。**`idl/greet.idl` 就是契约**：路由、参数怎么绑定、校验规则、
OpenAPI 文档，全部来自它。`idl/gen.sh` 用 [`gs-http-gen`](../../../../gs/gs-http-gen)
处理它，产出与框架无关的路由（`greet.Routers`）；应用实现生成的 `GreetService`，再由
`starter-gin/router` 把路由挂到 gin 上。没有任何 handler 手工解析参数或检查规则。

## 验证

`check.sh` 先重新生成 `idl/greet` 和 `idl/openapi.json`，与已提交的文件不一致就失败，所以它运行的
代码就是 IDL 所描述的。然后在进程内运行示例，示例从外部断言生成的路由：路径参数和查询参数已绑定；
超出 IDL 长度限制的名字以 400 被拒，且没有任何 handler 代码参与；合法订单被回显；`count` 越界和
缺失 `count` 都以 400 被拒；SSE rpc 默认流式返回三个事件，按请求返回五个。`check.sh` 要求
`SMOKE OK` marker，最后确认监听端口已释放。

## 功能

- **IDL 定义的路由**：`GET /greet/{name}`、`POST /orders`、`GET /ticks`（SSE），每个在 IDL 里只有几行
- **生成的绑定**：路径参数、`verbose` 查询参数和 JSON body 都由生成的代码绑定
- **生成的校验**：`len($) <= 32`、`$ > 0 && $ <= ORDER_COUNT_MAX` 以及 `required` 字段，都在
  handler 运行之前生效
- **生成的 OpenAPI**：`idl/openapi.json`（3.0.3）由同一份 IDL 导出，就是 `starter-swagger` 提供的
  那份文档
- **一行框架相关代码**：`router.Mount`（包 `go-spring.org/starter-gin/router`）就是示例对 gin 的全部了解

## 各部分如何衔接

```go
routers := greet.Routers(&greetService{}, router.NewRequestContext)
router.Mount(s.Engine, routers)
```

`greet.Routers` 返回 `[]httpsvr.Router`——方法、pathidl 风格的模式（`/greet/{name}`）和一个普通的
`http.HandlerFunc`。`router.Mount` 把模式翻译成 gin 的写法（`/greet/:name`），并把每个 handler 注册在一个
闭包后面，由闭包把 `*gin.Context` 存到请求上，`router.NewRequestContext` 从那里读路径参数——生成的
handler 自己从不碰 gin。

### 错误响应由应用决定

`httpsvr` 默认的错误处理器把所有失败都回成 500 纯文本。解码、绑定或校验不过的请求是调用方的错，
所以示例装了 `httpsvr.JSONErrorHandler`，把这类错误回成 400 JSON：`ReadRequest` 把它们包成
`*httpsvr.RequestError` 返回，处理器靠这个类型把它们和写响应失败区分开。

### 关于生成器要知道的两点

- `const int` 会生成 `int64`，不能和 `len()` 的 `int` 结果比较。因此字符串长度限制在 IDL 里直接写成
  字面量。
- 每个 rpc 都需要 `contentType` 和三个超时注解，并且 `.idl` 文件旁要有一个 `meta.json`；工具从它的
  工作目录读取这两样。

## 配置

`conf/app.properties`：

```properties
spring.gin.api.addr=127.0.0.1:8035
```

## 手动测试

修改 IDL 后重新生成，然后启动服务并保持运行：
```bash
cd starter/starter-gin/examples/idl
./idl/gen.sh
go run . -manual
```

在另一个终端执行验证命令：
```bash
curl -i http://127.0.0.1:8035/greet/Ada
# -> 200，{"greeting":"Hello, Ada!"}

curl -i 'http://127.0.0.1:8035/greet/Ada?verbose=true'
# -> 200，{"greeting":"Hello, Ada, Ada!"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8035/orders
# -> 200，{"order_id":"ord-book","item":"book","count":2}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8035/orders
# -> 400，{"error":"validate error: validate failed on \"CreateOrderReq\": ..."}

curl -i 'http://127.0.0.1:8035/ticks?count=3'
# -> 200，text/event-stream，三个事件
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 用仓库内源码构建生成器，确认已提交的生成代码是最新的，再通过 `scripts/smoke/lib.sh`
构建并运行示例。示例用 `smoke.Main` 自断言上面每个功能，最后打印 `SMOKE OK`；`check.sh` 要求这个
marker，然后确认优雅退出后 8035 端口不再接受连接。退出码 0 表示通过。只需要 Go 工具链。
