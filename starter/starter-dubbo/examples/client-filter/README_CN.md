# starter-dubbo 示例：consumer filter

`examples/provider-filter` 的消费方版本。一个进程既服务一个经典 Dubbo provider，又通过 starter 提供的进程级
`*client.Client` 消费它，中间挂一个自定义 **consumer filter**。

filter 通过 dubbo-go 自己的 `extension.SetFilter` 注册，由容器注入的 bean 构造，并在原生文件里用
`consumer.filter` 选中。starter 不加上任何包装。注册 filter 的 setup bean 会先于 reference 被 Dial，
这正是 consumer filter 需要的时机：dubbo-go 在 `Dial` 期间构建 reference 的 filter 链。

示例不依赖注册中心：reference 直接连 `127.0.0.1:20007`。

## 验证

示例用一个经典 Dubbo provider 和 consumer filter；断言读取的是 filter 修改过的那个 bean，
所以"filter 没执行"或"跑在别的实例上"都会失败。`check.sh` 同时确认直连调用成功且端口已释放。

## 功能

- **代码注册、配置选择**：应用调用 `extension.SetFilter("gate", ...)`，`conf/dubbogo.yaml` 用
  `consumer.filter: gate` 选中它。
- **注入依赖**：filter 工厂闭包捕获容器构建的 `*gate` bean。断言读取的就是 filter 修改的同一个 bean，
  因此“filter 没执行”或“执行在另一个实例上”都会失败。
- **starter 的 `*client.Client`**：typed reference 依赖 starter 从原生文件构建的 client bean，Dial 一次后
  复用连接。
- **consumer filter 的时机**：在 reference 依赖的 bean 里注册，早于 `Dial` 构建 filter 链。provider
  filter 则是在 `Serve` 之前注册，见 `examples/provider-filter`。

## 直连的注意事项

直连 URL 的 reference 会在 `Dial` 期间立刻建立连接；对端不可达时 dubbo-go 会 panic（它在 nil invoker
上构建调用链）。所以 runner 会先等监听端口，再 Dial。注册中心模式的 reference 没有这个约束：`Dial` 只
创建 directory，provider 可以稍后才出现。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.addr=127.0.0.1:20007
spring.dubbo.server.api.driver=api
spring.dubbo.server.api.protocol=dubbo
```

`conf/dubbogo.yaml`：

```yaml
dubbo:
  application:
    name: greeter-client-filter
    module: examples/client-filter
  consumer:
    filter: gate
    check: false
    retries: 0
```

`check: false` 是必需的：reference 在本进程开始服务之前就被 Dial 了；`retries: 0` 让失败立刻暴露。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。runner 调用 `Echo`，同时断言响应和 filter 的记录，
打印 `SMOKE OK` 并发送 SIGTERM；`check.sh` 要求这个 marker，然后确认优雅退出后 20007 端口不再接受连接。
不需要任何外部服务。
