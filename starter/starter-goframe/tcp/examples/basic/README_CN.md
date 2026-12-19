# starter-goframe/TCP Basic

[English](README.md) | [中文](README_CN.md)

一个裸 TCP 服务端，应用的 `Server` bean 通过 `Instance.TCP` 上的 `SetHandler` 绑定行处理器。

## 展示内容

**1. `Instance.TCP` 是原生服务端。** `Server` bean 调用 `NewInstance`，拿到它并挂上
处理器；starter 不绑定任何东西。

**2. 连接归处理器所有。** 它读取换行分隔的行、回显，并在对端断开时关闭
`*gtcp.Conn`。

**3. 业务错误是协议选择。** 保留行 `fail` 回复 `ERROR: refused`，说明回复由
处理器而非 starter 定义。

**4. 停机关闭监听器。** 示例断言容器停止后端口已释放。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-tcp.api.addr=:18003
spring.goframe-tcp.api.name=goframe-tcp-example
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
nc 127.0.0.1 18003
# 输入：ping <回车>  -> 回显
# 输入：fail <回车>  -> ERROR: refused
```

## 冒烟测试

```bash
./check.sh
```

示例通过真实 TCP 连接往返两行文本与一个业务错误，打印 `SMOKE OK`；脚本检查该
标记以及 SIGTERM 优雅停机。无需外部服务。
