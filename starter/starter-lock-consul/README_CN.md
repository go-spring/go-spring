# starter-lock-consul

[English](README.md) | [中文](README_CN.md)

`starter-lock-consul` 将 [Consul](https://www.consul.io/) 接入
[`go-spring.org/cloud/lock`](../../cloud/lock) 定义的 `lock.Locker`
抽象，作为**分布式锁后端**。空导入该 starter 会为
`spring.lock.<name>` 下 `backend=consul` 的每一项注册一个以实例名为名的 `lock.Locker` Bean，每个 Bean 各自持有
一个自动续约的 Consul 会话。

由于注入的类型是中立的 `lock.Locker` 接口，在 Redis、etcd 与 Consul 三种后端
之间切换只需替换一行空导入，业务代码无需改动。

## 安装

```bash
go get go-spring.org/starter-lock-consul
```

## 快速开始

### 1. 导入包

```go
import _ "go-spring.org/starter-lock-consul"
```

### 2. 配置一个锁实例

在[配置文件](examples/basic/conf/app.properties)中按名字添加实例：

```properties
spring.lock.jobs.backend=consul
spring.lock.jobs.address=127.0.0.1:8500
spring.lock.jobs.ttl=30s
spring.lock.jobs.key-prefix=demo/lock/
```

### 3. 注入并使用 `lock.Locker`

```go
import "go-spring.org/cloud/lock"

type Service struct {
    Locker lock.Locker `autowire:"jobs"`
}

func (s *Service) Run(ctx context.Context) error {
    l, ok, err := s.Locker.TryAcquire(ctx, "nightly-sync")
    if err != nil {
        return err
    }
    if !ok {
        return nil // 其他副本正在执行
    }
    defer l.Unlock(ctx)

    select {
    case <-l.Lost():
        return errors.New("lost lock, aborting")
    default:
    }
    return doWork(ctx)
}
```

## 配置项

所有配置都在 `spring.lock.<name>` 前缀下；条目声明 `backend=consul`，
bean 名就是 `<name>` 本身。

> **迁移（2026-11）**：条目从 `spring.lock.consul.<name>` 改为
> `spring.lock.<name>` + `backend=consul`；bean 名去掉 `consul.` 前缀。

| 键                  | 默认值    | 说明                                                             |
|---------------------|-----------|------------------------------------------------------------------|
| `backend`           | 必填      | 必须为 `consul`；starter 据此认领该实例。                        |
| `address`           | 必填      | Consul agent 地址，如 `127.0.0.1:8500`；为空时启动阶段 fail-fast。|
| `scheme`            | `http`    | `http` 或 `https`；开启 TLS 时自动升级为 `https`。               |
| `token`             | (空)      | Consul ACL 令牌（与每次加锁的 fencing token 无关）。             |
| `ttl`               | `30s`     | 会话 TTL；Consul 允许范围 `[10s, 86400s]`，由 `api.Lock` 自动续约。|
| `monitor-retries`   | `5`       | 领导权监视器对瞬时一致性错误的容忍次数；`0` 恢复 Consul 默认（首次错误就触发 Lost）。 |
| `monitor-retry-time` | `2s`     | 监视器重试间隔。 |
| `key-prefix`        | `lock/`   | 会拼接到每个 Key 前面，便于多应用共用同一 Consul 集群。          |
| `ping`              | `false`   | 启动探活：一次 catalog 读，只证明 agent 可达、token 有效，不做加锁路径验证；默认关闭，agent 未就绪不阻塞启动。 |
| `ping-timeout` | `1500ms` | `ping` 启动探测的预算：单次读；只在 agent 确实慢时调大。 |
| `health`            | `true`    | 是否为该实例注册 `health.Indicator`（经 starter-actuator 参与 readiness/startup）；`false` 则不进聚合健康报告。 |
| `tls.enabled`       | `false`   | 是否启用到 Consul agent 的 TLS。                                 |
| `tls.server-name`   | (空)      | 覆盖用于校验服务器证书的主机名。                                 |
| `tls.ca-file`       | (空)      | 用于校验 agent 证书的 CA PEM 束。                                |
| `tls.cert-file`     | (空)      | mTLS 客户端证书。                                                |
| `tls.key-file`      | (空)      | mTLS 客户端私钥。                                                |

## Leader 选举

任意 `lock.Locker` 都能与 `lock.NewElection` 组合，因此同一份选举代码可以在
不同后端间无缝切换：

```go
e, err := lock.NewElection(lock.ElectionConfig{
    Locker: locker,
    Key:    "singleton-worker",
    OnStartedLeading: func(ctx context.Context) {
        // ctx 被取消前，我是 Leader。
    },
})
if err != nil {
    panic(err)
}
go e.Run(ctx)
```

## 工作原理

- 每个实例持有自己的 `*consul/api.Client`，由绑定的 `Config` 构造。
- 每次 `Acquire` / `TryAcquire` 都会用配置的 `SessionTTL` 构建一个新的
  `*api.Lock`；持锁期间 Consul 会自动续约会话。
- 此处不适用 `renew-interval`：Consul 在 `api.Lock` 内按 TTL/2 续约，因此正数的
  per-call `lock.WithRenewInterval` 是无操作，负数（关闭续约）会被显式拒绝。
- `api.Lock.Lock` 返回的 `<-chan struct{}` 直接作为句柄的 `Lost()`，因此会话
  失效或 agent 分区时业务临界区能立即感知。
- `Unlock` 释放锁并销毁会话，具备幂等性；`api.ErrLockNotHeld` 视为无害的
  "已释放" 信号，不会向上层抛错。

## 日志 tag

`cloud/lock` 的运行期日志使用 tag `_app_lock_access`（lock 访问日志——每次 acquire、
try_acquire、unlock，以及持锁期间发生的丢锁）。如需与主日志分开单独调整，可为该 tag 绑定
独立的 logger：

```properties
logger.lock_access.type=Logger
logger.lock_access.level=WARN
logger.lock_access.tag=_app_lock_access
```

## 设计说明

* **自持客户端——没有 `client=` 键。** Consul 未提供 `starter-redigo` 那种可共享的客户端，因此每个实例从绑定的配置构建并自持一个 `*consul/api.Client`，并在 destroy 时关闭。本 starter 无法复用应用提供的连接。
* **会话 TTL 被钳制到 Consul 的窗口内。** Consul 会话只接受 `[10s, 86400s]` 范围内的 TTL；配置值（或逐次调用的值）超出该范围时会被钳制——低于 10s 向上补，高于 24h 向下压——因此短 TTL 仍能启动，而不是在创建会话时失败。运行时生效的是钳制后的有效 TTL。
* **`scheme=https` 不等于 TLS。** `scheme` 只选择 URL 协议；真正可用的 TLS 连接需要 `tls.enabled=true` 以及 cert/CA 字段。只设 `scheme=https` 会拨号失败。
