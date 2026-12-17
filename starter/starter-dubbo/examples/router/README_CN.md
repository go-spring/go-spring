# starter-dubbo 示例：条件路由

一个进程把经典 Dubbo provider 注册到 ZooKeeper，并通过同一个注册中心把它消费回来，因此路由链上有真实的
invoker 可过滤。规则放在 dubbo-go 的配置中心里，既不在原生文件，也不在 Go-Spring 配置里。

规则是：

```
configVersion v3.1, scope service, force true
method=Blocked  =>  host!=127.0.0.1
```

唯一的 provider 在 `127.0.0.1` 上，所以：

- `Echo` 不受影响（规则的 from 条件只写了 `Blocked`），调用成功。
- `Blocked` 命中规则，被路由到空集合，返回 “No provider available”。

这一对结果就是断言：路由生效并且真的在过滤，而不是被忽略。

## 验证

`check.sh` 把规则和配置中心启动键写入 ZooKeeper，示例随后断言这一对结果：`Echo` 未命中规则、
正常成功；`Blocked` 命中规则被路由到空集合而失败。两者同时成立才证明路由规则真的生效，
且 provider 是经注册中心被找到的。

## 功能

- **条件路由**：由 dubbo-go 配置，从配置中心的 `<interface>::.condition-router` 动态读取。没有 starter
  API，也没有 Go-Spring key。
- **一个 ZooKeeper，两个角色**：注册中心提供 invoker；配置中心提供规则。
- **经典 Dubbo 协议**：不需要 IDL 或代码生成；因为客户端默认是 triple，引用时必须显式选择 `dubbo`
  （`client.WithProtocolDubbo`）。
- **自断言**：只有“允许的调用成功 + 被过滤的调用失败”两件事都成立，示例才打印 `SMOKE OK`。

## 规则内容

`conf/rule.json`，由 `check.sh` 写入。它是单行 JSON，也是合法 YAML，因此 `zkCli` 不需要处理多行转义：

```json
{"configVersion":"v3.1","scope":"service","key":"com.example.EchoService","force":true,"enabled":true,"runtime":true,"conditions":[{"from":{"match":"method=Blocked"},"to":[{"match":"host!=127.0.0.1","weight":100}]}]}
```

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.addr=127.0.0.1:20006
spring.dubbo.server.api.driver=api
spring.dubbo.server.api.protocol=dubbo
```

`conf/dubbogo.yaml`：

```yaml
dubbo:
  application:
    name: greeter-router
    module: examples/router
  registries:
    zk:
      protocol: zookeeper
      address: 127.0.0.1:2181
  config-center:
    protocol: zookeeper
    address: 127.0.0.1:2181
    data-id: router.json
    file-extension: json
    group: dubbo
    namespace: dubbo
  consumer:
    request-timeout: 3s
    retries: 0
```

`retries: 0` 很重要：failover 重试会在报告路由失败前先重试调用。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 启动 ZooKeeper，写入 `router.json`（启动 key，内容为空）和规则节点，运行示例，并要求同时出现
`SMOKE OK` 与 `Blocked filtered:` 行。compose 项目在退出时清理。没有 docker 时优雅跳过。
