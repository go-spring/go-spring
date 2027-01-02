# starter-dubbo 服务发现示例（ZooKeeper）

一个 Triple provider 把自己注册进 ZooKeeper；调用方按 interface 与 group 通过注册中心解析
`greet.GreetService`，全程不写死服务端地址。

[English](README.md) | [中文](README_CN.md)

## 验证

provider 按原生文件配置把服务注册进 ZooKeeper，consumer 按 interface + group 从同一注册中心解析；
`check.sh` 启动 ZooKeeper 后断言发现调用成功（退出码为 0）。

## 演示什么

**1. 注册中心来自 dubbo-go 自己的配置文件，不是 starter 的配置键。**
`spring.dubbo.global.config-file` 指向 `conf/dubbogo.yaml`，它的 `dubbo:` 块被原样交给 instance：

```yaml
dubbo:
  application:
    name: greeter-naming
  registries:
    zk:
      protocol: zookeeper
      address: 127.0.0.1:2181
  consumer:
    request-timeout: 2s
    retries: 1
    check: false
```

starter 侧只剩 server 条目；服务由与条目同名的 `Server` bean 注册。示例的 `Server` bean 注入
`*StarterDubbo.Assembly`，用 `asm.NewServer` 建出本条目的 server，再在 `instance.Native` 上注册
服务：

```go
func init() {
    gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("naming")
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
    instance, err := s.asm.NewServer(name, config)
    if err != nil {
        return nil, err
    }
    if err := greet.RegisterGreetServiceHandler(instance.Native,
        &GreetProvider{instance: name}, server.WithGroup("naming")); err != nil {
        return nil, err
    }
    return instance, nil
}
```

server 开始服务时，dubbo-go 把应用实例发布到 `/services/<应用名>/<ip:port>`，接口元数据由该实例的
metadata service 提供。starter 不参与这些。

**2. 消费方建在同一个进程级 instance 上。** starter 的 `*client.Client` 建在该 instance 上并由容器
注入，文件的 `registries` 与 `consumer:` 默认值直接生效，不需要第二个 instance，也没有硬编码
注册中心：

```go
// runTest 的匿名结构体注入 starter 的 *client.Client；reference 只指定 group。
svc, _ := greet.NewGreetService(ts.Client, client.WithGroup("naming"))
```

`conf/dubbogo.yaml` 里的 `consumer.check: false` 让 reference 在 provider 注册传播完成前也能 dial；
示例用自己的调用重试等待 provider。`client.WithGroup` 必须与上面的 `server.WithGroup` 一致。

**3. 注册中心里的发现过程可见。** 脚本先启动 ZooKeeper；示例运行日志会显示：订阅初始实例数为 0 →
收到 1 个实例的通知 → 从 provider 的 metadata service 取元数据 → 解析出 endpoint
`tri://127.0.0.1:20003/greet.GreetService`。

**4. provider 注册的地址必须能被消费方访问。** 本示例两个角色都跑在宿主机，只有 ZooKeeper 在 docker 里，
因此注册的 `127.0.0.1:20003` 正是消费方拨号的地址。ZooKeeper 不主动探测 provider，所以不存在
Consul/Nacos 那种容器到宿主的健康检查问题。

## 边界：同一协议种类至多一个 served server、一个应用

dubbo-go 对同一协议种类在每个进程只服务一个 server（内部 health/reflection 服务按协议种类名全局
存放），且应用级元数据注册表按 registry id 存放。因此本示例只服务一个 tri provider，并把消费方放在
同一进程、同一应用名（`greeter-naming`）下：ZooKeeper 用该应用名列出实例，
引用的 interface→application 映射也解析到它。

要演示负载均衡，请让每个 provider 各自独立进程（或 module），使用不同端口、相同应用名与 group；
上面的消费方代码不变，dubbo-go 的 random 负载均衡会在健康实例间分摊调用。不要在本进程再加一个同协议种类
的 server：启动会因 `service already defined` 失败。

## 目录

- `main.go`：注册 provider 的 `Server` bean，以及自断言的消费方
- `conf/app.properties`：一个 server 条目
- `conf/dubbogo.yaml`：原生 dubbo-go 配置（应用名、ZooKeeper 注册中心与 consumer 默认值）
- `docker-compose.yml`：只有 ZooKeeper，带 `ruok` 健康检查
- `check.sh`：经 `scripts/smoke/lib.sh` 启动 ZooKeeper、运行示例、要求退出码为 0

## 配置

`conf/app.properties`：

```properties

spring.dubbo.server.naming.addr=127.0.0.1:20003
spring.dubbo.server.naming.protocol=tri
spring.dubbo.global.config-file=conf/dubbogo.yaml
```

ZooKeeper 地址在 `conf/dubbogo.yaml` 的 `dubbo.registries` 里，是 dubbo-go 原生配置，不是 starter
配置键。

## 手动验证

终端 1，启动注册中心：
```bash
docker-compose -f docker-compose.yml up -d zookeeper
```

终端 2，运行自断言示例（启动 provider、发现它、调用并退出）：
```bash
go run .
```

若要让 provider 常驻、从另一个进程调用，运行 `go run . -manual`，并用「演示什么」里的消费方代码片段
写一个独立程序。

## 冒烟测试

```bash
GOWORK=off ./check.sh
```

`check.sh` 需要 docker：启动 ZooKeeper、等待健康检查、运行示例、要求退出码为 0；退出时 lib 会
tear down compose 项目。退出码 0 表示通过；没有 docker 时脚本优雅跳过。
