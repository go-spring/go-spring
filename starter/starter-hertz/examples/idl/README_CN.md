# starter-hertz Example

单实例，提供一份由 IDL 定义的 API。**`idl/greet.idl` 就是契约**：路由、参数怎么绑定、校验规则、
OpenAPI 文档，全部来自它。`idl/gen.sh` 用 [`gs-http-gen`](../../../../gs/gs-http-gen)
处理它，产出与框架无关的路由（`greet.Routers`）；应用实现生成的 `GreetService`，再由 `hertzidl.go`
里的 hertz 桥接把路由挂上去。没有任何 handler 手工解析参数或检查规则。

## 验证

`check.sh` 先重新生成 `idl/gen` 和 `idl/openapi.json`，与已提交的文件不一致就失败，所以它运行的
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
- **约 165 行框架相关代码**：`hertzidl.go` 是唯一知道 hertz 存在的文件——比 net/http 框架上多，
  因为桥接是双向的

## 各部分如何衔接

```go
mountRouters(s.Hertz(), greet.Routers(&greetService{}, newRequestContext))
```

`greet.Routers` 返回 `[]httpsvr.Router`——方法、pathidl 风格的模式（`/greet/{name}`）和一个普通的
`http.HandlerFunc`。生成的 handler 是 net/http 代码，而 hertz 不是 net/http 的 server，所以桥接是双向的：

- **请求。** `toHTTPRequest` 从 hertz 的 `RequestContext` 重建出它们读取的 `*http.Request`——方法、
  请求 URI、header 和 body——并把复制出来的路径参数存在请求的 context 上，`newRequestContext` 再取回来。
  模式用 `pathidl` 翻译成 hertz 的写法（`/greet/:name`）。
- **响应。** `hertzResponseWriter` 是它们写入用的 `http.ResponseWriter`。handler 提交状态码和 header
  时，它们被拷到 hertz 的响应上；body 进入一根 pipe，pipe 的读端被设为响应 body 流。

SSE rpc 能流式输出靠的就是这根 pipe：handler 这一侧每写一次，hertz 读到就转发一次，事件在产生的
那一刻到达客户端。hertz 的 handler 要等生成的 handler 提交了状态码和 header 才返回，因为 hertz 在那
之后才序列化它们；生成的 handler 随后在它旁边继续跑，客户端断开时它的 context 被取消。生成的 handler
通过那个 `httpsvr.RequestContext` 读路径参数，从不碰 hertz。

### 错误响应由应用决定

`httpsvr` 默认的错误处理器把所有失败都回成 500 纯文本。解码、绑定或校验不过的请求是调用方的错，
所以示例装了一个 `httpsvr.ErrorHandler`，把这类错误回成 400 JSON。这些错误没有类型，只有 `httpsvr`
包装时加上的固定消息前缀，处理器匹配的就是前缀。

### 关于生成器要知道的两点

- `const int` 会生成 `int64`，不能和 `len()` 的 `int` 结果比较。因此字符串长度限制在 IDL 里直接写成
  字面量。
- 每个 rpc 都需要 `contentType` 和三个超时注解，并且 `.idl` 文件旁要有一个 `meta.json`；工具从它的
  工作目录读取这两样。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8057
spring.hertz.api.driver=api
```

## 手动测试

修改 IDL 后重新生成，然后启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/idl
./idl/gen.sh
go run . -manual
```

在另一个终端执行验证命令：
```bash
curl -i http://127.0.0.1:8057/greet/Ada
# -> 200，{"greeting":"Hello, Ada!"}

curl -i 'http://127.0.0.1:8057/greet/Ada?verbose=true'
# -> 200，{"greeting":"Hello, Ada, Ada!"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8057/orders
# -> 200，{"order_id":"ord-book","item":"book","count":2}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8057/orders
# -> 400，{"error":"validate error: validate failed on \"CreateOrderReq\": ..."}

curl -i 'http://127.0.0.1:8057/ticks?count=3'
# -> 200，text/event-stream，三个事件
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 用仓库内源码构建生成器，确认已提交的生成代码是最新的，再通过 `scripts/smoke/lib.sh`
构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，最后打印 `SMOKE OK`；`check.sh` 要求这个
marker，然后确认优雅退出后 8057 端口不再接受连接。退出码 0 表示通过。只需要 Go 工具链。
