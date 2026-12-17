# starter-dubbo 示例：插件

一个进程级 dubbo instance、一个经典 Dubbo server、一个自定义 provider filter。这个示例回答一个设计
问题：**dubbo-go 的扩展机制需不需要 Go-Spring 再包一层？** 不需要。

filter 通过 dubbo-go 自己的 `extension.SetFilter` 在 `Driver` 里注册，由容器注入的 bean 构造，
并在原生 `dubbogo.yaml` 里按名字选用。starter 不加上任何包装。

示例不依赖注册中心：冒烟客户端直接直连 `127.0.0.1:20002`。

## 验证

断言读取的是 provider filter 修改过的 bean，"filter 没执行"或"跑在别的实例上"都会失败；
经典 Dubbo 直连调用证明 `provider.filter` 指向的 filter 链在 `Serve` 时正确构建。
`check.sh` 同时确认端口释放。

## 功能

- **代码注册、配置选择**：应用调用 `extension.SetFilter("gate", ...)`，`conf/dubbogo.yaml` 用
  `provider.filter: gate` 选中它。名字就是两者之间唯一的契约。
- **注入依赖**：filter 工厂闭包捕获容器构建的 `*gate` bean。冒烟断言读取的就是 filter 修改的同一个
  bean，因此“filter 没执行”或“执行在另一个实例上”都会失败。
- **注册时机**：`Driver` 在容器构建完 bean 之后、`Serve` 之前运行；dubbo-go 在 Export（`Serve`）
  时构建 provider filter 链，所以构建链时名字已经可解析。
- **经典 Dubbo 协议**：不需要 IDL 或代码生成；dubbo-go 通过反射调用 provider 导出的方法。

## 哪些插件能吃到依赖注入

| 插件类型 | 解析时机 | 从哪里注册 |
| --- | --- | --- |
| filter、cluster、load balance、router | 每次调用 / Export 时 | `Driver` 或任意 bean 构造器；可以捕获注入的 bean |
| registry、config center、metadata report、otel exporter、logger | `dubbo.NewInstance` 构建 instance 期间 | 包 `init()`；拿不到注入依赖 |

第二组在容器完成启动之前就被解析，即便加一个 Go-Spring 专属接缝也无法更早地创建 bean。`init()` 就是
dubbo-go 为它们文档化的注册路径。

## 注意

`provider.filter` **替换**默认的 provider filter 列表
（`echo,token,accesslog,tps,generic_service,execute,pshutdown`），不是追加。如果你依赖其中某些内置
filter，需要在同一个值里把它们一起写上。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.addr=127.0.0.1:20002
spring.dubbo.server.api.driver=api
spring.dubbo.server.api.protocol=dubbo
```

`conf/dubbogo.yaml`：

```yaml
dubbo:
  application:
    name: greeter-filter
    module: examples/provider-filter
  provider:
    filter: gate
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例调用 `Echo`，同时断言响应和 filter 的记录，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 20002 端口不再接受连接。退出码 0
表示通过。不需要任何外部服务。
