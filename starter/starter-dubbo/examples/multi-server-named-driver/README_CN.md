# starter-dubbo 多 Server 示例

一个进程级 dubbo instance 上服务**两个不同协议的 server**：`tri` server 导出生成的 Triple 服务，
经典 `dubbo` server 导出非 IDL 的 `EchoService`，走的是 Java 消费方同样的方法反射路径。两者都是
同一 instance 的 bean，共享应用身份和 instance 携带的全部原生能力。

[English](README.md) | [中文](README_CN.md)

## 验证

同样两个协议的 server，但每个条目用 `driver` 指名自己的 `Driver` bean。
示例断言两次调用都成功，`check.sh` 确认两个端口释放，证明按条目显式选择注册函数生效。

## 演示什么

**1. starter 的单位是 server，不是 instance。** `spring.dubbo.server.<name>` 每条创建一个
`gs.Server`，全部建在 `spring.dubbo.global` 配置的那一个 instance 上。每条目用显式配置指定注册
它服务的 `Driver` bean，不靠 bean 命名约定：

```properties
spring.dubbo.server.tri.driver=tri
spring.dubbo.server.dubbo.driver=dubbo
```

```go
gs.Provide(func() StarterDubbo.Driver { /* 注册 triple 服务 */ }).Name("tri")
gs.Provide(func() StarterDubbo.Driver { /* 注册 EchoService */ }).Name("dubbo")
```

Driver 不会按传入的 `name` 分支（`scripts/check-driver-name.sh` 会拒绝），所以服务不同的 server 就是不同的
bean；所有 server 共用一个 bean 是"装配相同"时用的形态，由 `spring.dubbo.server.default-driver` 写一次选中。
容器里有多个 `Driver` 时留空即歧义报错，所以本示例两个条目都写明。

**2. 能共存的关键是协议种类不同。** dubbo-go 把内部 health 与 reflection 服务导出到按协议种类索引的
进程级全局 map，因此同种类的第二个 server 会报 `service already defined`。`tri` + `dubbo` 的 key
不同，可以同时服务。

**3. 协议调优也是原生配置。** tri server 的 4KiB 接收上限写在文件 `protocols.tri.triple` 块里，
条目只提供 `addr`。自测发一个 8KiB 请求，断言 tri 返回 `ResourceExhausted`，而 dubbo server 不受影响。

**4. 经典 Dubbo 不需要代码生成器。** `EchoProvider` 是普通 Go 结构体：dubbo-go 反射它的导出方法，
`Reference()` 固定接口名，消费方用 dubbo 协议客户端按该名字 dial。这正是跨语言消费方走的路径。

## 目录

- `idl/proto`：`tri` server 使用的生成 Triple 服务
- `main.go`：两个具名 `Driver` bean、两个 provider 与自断言
- `conf/app.properties`：一个 global 块 + 两个 server 条目

## 配置

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml

spring.dubbo.server.tri.addr=127.0.0.1:20000
spring.dubbo.server.tri.protocol=tri
spring.dubbo.server.tri.driver=tri
spring.dubbo.server.dubbo.addr=127.0.0.1:20001
spring.dubbo.server.dubbo.protocol=dubbo
spring.dubbo.server.dubbo.driver=dubbo
```

`conf/dubbogo.yaml` 调优 tri 协议（自测断言的 4KiB 上限），端点仍由条目提供：

```yaml
dubbo:
  application:
    name: multi-server
  protocols:
    tri:
      name: tri
      triple:
        max-server-recv-msg-size: 4KiB
```

两个客户端都直连各自 server，不涉及注册中心。

## 手动测试

终端 1，启动进程并保持运行：

```bash
cd starter/starter-dubbo/examples/multi-server-named-driver
go run . -manual
```

终端 2，调用 Triple server（独立程序自己建 client；应用内代码注入 starter 的
`*client.Client`）：

```go
svc, _ := greet.NewGreetService(cli, client.WithURL("127.0.0.1:20000"))
resp, _ := svc.Greet(ctx, &greet.GreetRequest{Name: "multi"})
// -> "tri: Hello, multi!"
```

再调用经典 Dubbo server：

```go
conn, _ := cli.Dial("com.example.EchoService",
    client.WithURL("dubbo://127.0.0.1:20001"),
    client.WithProtocolDubbo(),
)
var reply string
_ = conn.CallUnary(ctx, []any{"multi"}, &reply, "Echo")
// -> "dubbo: Hello, multi!"
```

验证完后按 Ctrl+C 停止。

## 冒烟测试

```bash
./check.sh
```

示例用 `gs.RunSmoke` 自断言两次调用并打印 `SMOKE OK`；`check.sh` 要求该标记，并在优雅退出后确认
20000 与 20001 端口都不再接受连接。无需外部服务。
