# starter-dubbo Example

一个配置好的 dubbo server，由 `driver` 键指定的 `Driver` bean 装配。starter 不注册服务，所以由 driver
注册示例的服务。示例不依赖注册中心：冒烟客户端直接直连 `127.0.0.1:20000`。

## 功能

- **ADD 形状的 Driver**：`alphaDriver` 嵌入 `StarterDubbo.DefaultDriver`，在 `Server.Dubbo()` 上注册生成的
  `greet.GreetServiceHandler`，由 `spring.dubbo.alpha.driver=dubboAlphaDriver` 选中
- **Driver 注入 bean**：`alphaDriver` 构造时注入 `GreetingWord` bean，处理器用这个 bean 的词打招呼——响应
  本身证明了装配期注入生效
- **REPLACE 形状的 Driver**：`betaDriver` 调用 `Config.InstanceOptions`，追加原生 `dubbo.WithModule(...)`
  option，构建 instance 及其 server 后注册。示例会装配它但不启动服务（见下方边界）
- **Triple 服务**：客户端通过 `tri` 协议调用 `Greet` 并校验响应
- **业务错误**：处理器返回普通 error，调用方收到 Triple 业务错误（`triple_protocol.CodeBizError`，码 17），
  且保留处理器的错误消息
- **Consumer 超时**：用 `client.WithClientRequestTimeout(100ms)` 构建的客户端，对 sleep 500ms 的处理器触发
  `CodeDeadlineExceeded`
- **Triple metadata**：`triple_protocol.AppendToOutgoingContext` 发送 `x-from`，处理器用
  `FromIncomingContext` 读出并在响应里回显
- **协议 group**：服务端用 `server.WithGroup` 以 group `alpha` 注册，客户端用 `client.WithGroup` 选择

## 边界：一个进程只能有一个真正服务的 server

dubbo-go 把导出的服务定义放在进程级全局 map 里，内部 health 与 reflection 服务又由每个 server 无条件导出、
没有按实例区分的 key。同一进程里第二个提供服务的 `${spring.dubbo.*}` 条目会在启动时报
`service already defined`，所以本示例只服务一个实例。REPLACE driver 在 `runTest` 里被构建以展示其装配
路径，但不启动第二个 server。starter 本身仍按条目创建 bean。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.dubbo.alpha.driver=dubboAlphaDriver
spring.dubbo.alpha.addr=127.0.0.1:20000
spring.dubbo.alpha.name=greeter-alpha
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-dubbo/example-basic
go run . -manual
```

终端 2，用直连客户端调用（group 为 `alpha`，与服务端注册一致）：
```go
cli, _ := client.NewClient(client.WithClientURL("127.0.0.1:20000"))
svc, _ := greet.NewGreetService(cli, client.WithGroup("alpha"))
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
