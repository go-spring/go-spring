# starter-trpc 服务注册发现示例（Consul）

同一个服务跑两个实例，都注册到 Consul；调用方只按服务名调用，由名字服务发现实例、由负载均衡决定打给谁。
停掉一个实例后，调用方只会打到剩下的那个。

[English](README.md) | [中文](README_CN.md)

## 学到什么

**1. 服务端怎么注册。** 名字服务是 trpc 的插件，分两步，全在 `provider/trpc_go.yaml` 里：

```yaml
plugins:
  naming:
    consul:
      address: ${CONSUL_ADDR}
      services:
        - trpc.helloworld.naming.Greeter   # 本进程提供的服务
server:
  service:
    - name: trpc.helloworld.naming.Greeter
      ip: ${PROVIDER_IP}
      port: ${PROVIDER_PORT}
```

插件在 `services` 下给每个服务注册一个 registry，框架**按 service 条目的名字**去找到它，两者名字必须一致。
监听成功后框架自动注册，进程优雅退出时自动反注册，代码里一行都不用写，只要匿名 import 插件。

**2. 调用方怎么发现。** target 写成 `consul://服务名` 而不是 `ip://地址`：

```yaml
client:
  service:
    - callee: trpc.helloworld.naming.Greeter
      target: consul://trpc.helloworld.naming.Greeter
      loadbalance: round_robin
```

`target` 的 scheme 就是选择器的名字。内置的负载均衡有 `round_robin`、`weight_round_robin`、
`consistent_hash`、`random`。

**3. `${...}` 是框架自带的占位符。** tRPC-Go 加载 yaml 时会用环境变量替换，所以一份文件可以跑任意多个实例，
每个实例只是环境变量不同。官方提醒：配置里除占位符外不要出现 `$`。

**4. 注册的地址必须能被 Consul 访问到。** Consul 用 TCP 健康检查探测每个实例，探测不到就标成 critical，
调用方也就看不到它。所以本示例把 provider、consumer 和 Consul 放在同一个 docker 网络里。
在容器化的 Consul 上注册 `127.0.0.1` 是最常见的错误：Consul 探测的是它自己。

**5. 一个 yaml 一份全局配置。** `NewServerWithConfig` 会把文件设成进程的全局配置，所以一个进程只有一个 server。
要多个实例，就是多个进程。

**6. 只调用不提供服务的进程**需要一个入口让框架文件被加载，否则插件和客户端后端都不会注册。
starter 为此提供了 `SetupFunc`：文件加载完、插件就绪后调用。consumer 就是这么写的。注意它的自测要先等
`SetupFunc` 发出就绪信号再跑——测试和容器装配是并发的。

## 代码结构

- `provider/`：一个服务实例。环境变量 `PROVIDER_INSTANCE`、`PROVIDER_IP`、`PROVIDER_PORT` 区分实例
- `consumer/`：按服务名调用，自断言哪些实例应答过
- `docker-compose.yml`：Consul、两个 provider、consumer，同一个网络
- `check.sh`：编排整个流程

## 冒烟测试

```bash
./check.sh
```

脚本会交叉编译出 Linux 二进制，依次验证：两个实例健康注册 → 调用方两边都能打到 → 停掉一个实例（优雅退出触发反注册）
→ 调用方只能打到剩下的那个。需要 docker，没有 docker 时自动跳过，退出码 0 表示通过。
