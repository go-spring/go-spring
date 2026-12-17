# starter-echo Example

[English](README.md) | [中文](README_CN.md)

一个实例，提供由 IDL 定义的 API。**`idl/greet.idl` 就是契约**：路由、参数怎么绑定、校验规则以及 OpenAPI
文档都来自它。`idl/gen.sh` 用 [`gs-http-gen`](../../../../gs/gs-http-gen) 处理它，产出与框架无关的
router（`greet.Routers`）；应用实现生成的 `GreetService`，`main.go` 里很小的 echo 适配器（`mount`）把
router 挂上去。没有哪个处理器手工解析参数或检查规则。

## 验证

`check.sh` 先重新生成 `idl/gen` 和 `idl/openapi.json`，与已提交的文件不一致就失败，所以它运行的代码就是
IDL 说的那样。然后在进程内运行示例，示例从外部断言生成的路由：路径和查询参数到达时已绑定；超出 IDL
长度限制的 name 以 400 被拒，不需要任何处理器代码；合法的订单被回显；越界的 `count` 和缺失的 `count`
都以 400 被拒；SSE rpc 默认流三个事件，按请求流五个。`check.sh` 要求 `SMOKE OK` marker，最后确认监听
端口已释放。

## 功能

- **IDL 定义路由**：`GET /greet/{name}`、`POST /orders`、`GET /ticks`（SSE）——各三行 IDL
- **生成的绑定**：路径参数、`verbose` 查询参数和 JSON body 都由生成的代码绑定
- **生成的校验**：`len($) <= 32`、`$ > 0 && $ <= ORDER_COUNT_MAX` 以及 `required` 字段，都在处理器
  运行之前生效
- **生成的 OpenAPI**：`idl/openapi.json`（3.0.3）由同一份 IDL 派生——就是 `starter-swagger` 提供的
  文档
- **约 40 行框架相关代码**：`mount` 和它的 `RequestContext` 是唯一知道 echo 存在的代码

## 各部分怎么拼起来

```go
mount(s.Echo(), greet.Routers(&greetService{}, newRequestContext))
```

`greet.Routers` 返回 `[]httpsvr.Router`——方法、pathidl 模式（`/greet/{name}`）和一个普通的
`http.HandlerFunc`。适配器做两件事：用 `pathidl` 把模式翻译成 echo 的写法（`/greet/:name`）；把每个
处理器包进一个闭包注册，闭包把 `echo.Context` 存到请求上，`newRequestContext` 再取回来。生成的处理器
通过那个 `httpsvr.RequestContext` 读路径参数，从不经过 echo。

### 错误是应用的决定

`httpsvr` 默认的错误处理器对所有失败都回 500 纯文本。解码、绑定或校验不过的请求是调用方的错，所以示例
装了一个 `httpsvr.ErrorHandler`，对这些情况回 400 JSON。这些错误没有类型——只有 `httpsvr` 包在外面的
固定消息前缀——所以只能按它来匹配。消息里写的是 Go 字段名（`CreateOrderReq.Count`），不是线上字段名。

### 关于生成器的两点

- `const int` 会生成为 `int64`，没法和 `len()` 的 `int` 比较。所以字符串长度限制在 IDL 里写成字面量。
- 每个 rpc 都需要 `contentType` 和三个超时注解，`.idl` 文件旁边还要有 `meta.json`；生成器从它的
  工作目录读这两样。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.echo.api.addr=127.0.0.1:8044
spring.echo.api.driver=api
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-echo/examples/idl
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i http://127.0.0.1:8044/greet/Ada
# -> 200，{"greeting":"Hello, Ada!"}

curl -i 'http://127.0.0.1:8044/greet/Ada?verbose=true'
# -> 200，{"greeting":"Hello, Ada, Ada!"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8044/orders
# -> 200，{"order_id":"ord-book","item":"book","count":2}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8044/orders
# -> 400，{"error":"validate error: validate failed on \"CreateOrderReq\": ..."}

curl -i 'http://127.0.0.1:8044/ticks'
# -> 200，text/event-stream，三个事件
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8044 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
