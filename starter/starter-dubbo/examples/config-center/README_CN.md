# starter-dubbo 示例：配置中心

一个进程级 dubbo instance、一个经典 Dubbo server，以及一个**只存在于 dubbo-go 配置中心**的
provider 默认值。这个示例展示两套配置系统如何保持边界：

- **Go-Spring** 拥有“有哪些 server、监听在哪里”（`spring.dubbo.server.*`）。
- **dubbo-go** 拥有 instance 以及 RPC 侧的 provider/consumer 默认值。它的 `config-center:` 块在
  `dubbo.NewInstance` 期间从 ZooKeeper 拉取 key，并覆盖 `conf/dubbogo.yaml` 里的同名配置。

服务端的 `group` 既不在文件里，也不在代码里：由 `check.sh` 写进 ZooKeeper。导出的服务 URL 与成功的直连
调用共同证明这个覆盖确实到达了 server。

## 验证

`check.sh` 先把服务 group 写入 ZooKeeper 再运行示例，断言直连调用成功**且**导出的 service URL
带 `group=center-group`——只有配置中心的覆盖到达 starter 构建的 server 时才会出现。

## 功能

- **配置中心**：原生文件里的 `config-center:`；中心的值覆盖文件里的同名 key，与 dubbo-go 文档一致。
- **单一有效来源**：starter 用 instance 初始化后的 live `InstanceOptions` 构建每个 server，因此配置中心
  （或配置中心下发的整份文件）应用的覆盖对 server 可见。server 不会自己重新解析文件。
- **经典 Dubbo 协议**：不需要 IDL 或代码生成；dubbo-go 通过反射调用导出方法。
- **不依赖注册中心**：冒烟客户端直连 `127.0.0.1:20005`。

## 为什么用 ZooKeeper + 单行 JSON

ZooKeeper 配置中心的路径是 `/dubbo/config/<group>/<data-id>`，而 `zkCli` 处理多行值很麻烦。示例写进去的
是单行 JSON，并配置 `file-extension: json`；JSON 同时也是合法 YAML，所以同一份内容换回默认 YAML 解析器
也能用。

## 配置中心提供了什么

`conf/center.json`（由 `check.sh` 写入）：

```json
{"dubbo":{"provider":{"services":{"com.example.EchoService":{"interface":"com.example.EchoService","group":"center-group"}}}}}
```

provider 之所以注册在 `center-group` 下，只因为配置中心提供了它；consumer 选择同一个 group。`check.sh`
还会额外检查导出的服务 URL 是否带 `group=center-group`。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.addr=127.0.0.1:20005
spring.dubbo.server.api.driver=api
spring.dubbo.server.api.protocol=dubbo
```

`conf/dubbogo.yaml`：

```yaml
dubbo:
  application:
    name: greeter-config-center
    module: examples/config-center
  config-center:
    protocol: zookeeper
    address: 127.0.0.1:2181
    data-id: dubbo.json
    file-extension: json
    group: dubbo
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 启动 ZooKeeper、写入节点、运行示例，并要求同时看到 `SMOKE OK` 和带 `group=center-group` 的
导出 URL。compose 项目在退出时清理。没有 docker 时优雅跳过。
