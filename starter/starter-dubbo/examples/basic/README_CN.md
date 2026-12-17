# starter-dubbo Example

一个进程级 dubbo instance 和一个 server。instance 的原生配置（应用名与 module）来自
`conf/dubbogo.yaml`；starter 不注册服务，所以由 `Driver` 注册示例的服务。示例不依赖注册中心：
冒烟客户端直接直连 `127.0.0.1:20000`。

## 验证

`check.sh` 在进程内运行示例：一个由 `spring.dubbo.server.alpha` 构建的 `tri` server、一个注入了
`GreetingWord` 的 `Driver` bean、以及直连客户端；断言覆盖回复内容、Triple 业务错误码、
consumer 超时、metadata 往返与 protocol group 选择，并确认优雅关闭后监听端口已释放。

## 功能

- **Driver**：`StarterDubbo.Driver` bean 在被交给它的 server 上注册生成的
  `greet.GreetServiceHandler`；`name` 是 server 条目名
- **Driver 注入 bean**：该 bean 构造时注入 `GreetingWord`，处理器用这个 bean 的词打招呼——响应本身
  证明了装配期注入生效
- **Triple 服务**：客户端通过 `tri` 协议调用 `Greet` 并校验响应
- **业务错误**：处理器返回普通 error，调用方收到 Triple 业务错误（`triple_protocol.CodeBizError`，码 17），
  且保留处理器的错误消息
- **Consumer 超时**：用 `client.WithClientRequestTimeout(100ms)` 构建的客户端，对 sleep 500ms 的处理器触发
  `CodeDeadlineExceeded`
- **Triple metadata**：`triple_protocol.AppendToOutgoingContext` 发送 `x-from`，处理器用
  `FromIncomingContext` 读出并在响应里回显
- **协议 group**：服务端用 `server.WithGroup` 以 group `alpha` 注册，客户端用 `client.WithGroup` 选择

## 边界：同一协议种类只能有一个真正服务的 server

dubbo-go 把导出的服务定义放在按协议种类索引的进程级全局 map 里，内部 health 与 reflection 服务又由每个
server 无条件导出、没有按 server 区分的 key。同一进程里第二个同种类 server 会在启动时报
`service already defined`；不同种类（`tri` + `dubbo`）可以并存。本示例只服务一个 `tri` server。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.alpha.addr=127.0.0.1:20000
spring.dubbo.server.alpha.driver=api
spring.dubbo.server.alpha.protocol=tri
```

`conf/dubbogo.yaml`：

```yaml
dubbo:
  application:
    name: greeter-alpha
    module: examples/basic
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-dubbo/examples/basic
go run . -manual
```

终端 2，用直连 reference 调用（group 为 `alpha`，与服务端注册一致）。独立程序没有容器，
因此自己建 client；应用内代码注入 starter 的 `*client.Client`，只加 reference：

```go
svc, _ := greet.NewGreetService(cli,
    client.WithURL("127.0.0.1:20000"),
    client.WithGroup("alpha"))
resp, _ := svc.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
// -> "Hello from alpha, Go-Spring!"
```

验证完后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，最后打印
`SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 20000 端口不再接受连接。退出码 0 表示通过。
不需要任何外部服务。
