# starter-dubbo 集中式多 Server 示例

一个进程级 dubbo instance 上服务**两个不同协议的 server**，由**一个 `RegisterFunc` 按条目名分发**：
`tri` server 导出生成的 Triple 服务，经典 `dubbo` server 导出非 IDL 的 `EchoService`，走的是 Java
消费方同样的方法反射路径。两者都是同一 instance 的 bean，共享应用身份和 instance 携带的全部原生能力。

[English](README.md) | [中文](README_CN.md)

## 验证

一个 instance 同时服务 `tri` 与经典 `dubbo` 两个 server，两个条目都不写 `register-func`，
因此共用唯一的分发式 `RegisterFunc`。示例断言两次直连调用都成功，`check.sh` 确认关闭后两个端口
均释放——共同证明不同协议种类可共存、单分发器可服务全部 server。

## 演示什么

**1. 一个分发器服务所有 server（集中式）。** `spring.dubbo.server.<name>` 每条创建一个
`gs.Server`，全部建在 `spring.dubbo.global` 配置的那一个 instance 上。没有条目写 `register-func`，
因此每条都拿到同一个 `RegisterFunc` bean，由它在函数里按名字分发：

```go
gs.Provide(func() StarterDubbo.RegisterFunc {
    return func(name string, s *server.Server) error {
        switch name {
        case "tri":
            return greet.RegisterGreetServiceHandler(s, &GreetProvider{})
        case "dubbo":
            return s.Register(&EchoProvider{}, nil, server.WithInterface("com.example.EchoService"))
        }
        return fmt.Errorf("unknown server entry %q", name)
    }
})
```

各 server 的注册逻辑仍可放在自己的包里：包导出注册函数，这个 switch 调用它。若想改成"每个 server
一个具名 bean、由配置显式选中"，见 [`examples/multi-server-named-register`](../multi-server-named-register/)。

**2. 能共存的关键是协议种类不同。** dubbo-go 把内部 health 与 reflection 服务导出到按协议种类索引的
进程级全局 map，因此同种类的第二个 server 会报 `service already defined`。`tri` + `dubbo` 的 key
不同，可以同时服务。

**3. 经典 Dubbo 不需要代码生成器。** `EchoProvider` 是普通 Go 结构体：dubbo-go 反射它的导出方法，
`Reference()` 固定接口名，消费方用 dubbo 协议客户端按该名字 dial。这正是跨语言消费方走的路径。

## 目录

- `idl/proto`：`tri` server 使用的生成 Triple 服务
- `main.go`：单个分发式 `RegisterFunc`、两个 provider 与自断言
- `conf/app.properties`：一个 global 块 + 两个 server 条目

## 配置

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml

spring.dubbo.server.tri.addr=127.0.0.1:20000
spring.dubbo.server.tri.protocol=tri
spring.dubbo.server.dubbo.addr=127.0.0.1:20001
spring.dubbo.server.dubbo.protocol=dubbo
```

两个客户端都直连各自 server，不涉及注册中心。

## 手动测试

终端 1，启动进程并保持运行：

```bash
cd starter/starter-dubbo/examples/multi-server-named-register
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
