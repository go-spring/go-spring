# starter-lock-memory

[English](README.md) | [中文](README_CN.md)

`starter-lock-memory` 把 [lock.MemoryLocker](../../cloud/lock/) 接入
Go-Spring，挂在与生产后端完全相同的 `spring.lock` 前缀下——配置键、bean 注入、
observe 包装全部一致，但零外部依赖即可运行。适用于本地开发、演示、以及消费锁的
代码的测试。

**不用于生产多副本协调**：锁的作用域是单进程。import 它就等于声明本部署单实例
运行；真需要协调时改 blank-import starter-lock-redis / -etcd / -consul / -k8s。

## 配置

| 键 | 默认值 | 说明 |
| --- | --- | --- |
| `backend` | 必填 | 必须为 `memory`；starter 据此认领实例。 |
| `health` | `true` | 注册 `lock-memory:<name>` 的 health.Indicator（供 starter-actuator 的 readiness/startup 探针使用）。设为 `false` 则不出现在聚合健康报告里。 |
| `ping` | `false` | 启动时跑一次探针，失败则启动失败。没有可拨的连接，探针做的是在进程内锁上取一把锁再释放。 |
| `ping-timeout` | `1500ms` | `ping` 启动探针的超时预算。 |

`ping` / `ping-timeout` / `health` 与其他后端同名、同义、同默认值，
把一个实例切到 memory 只需改 `backend` 一个值。

锁时序（TTL、续约、重试）不在此配置：它们由每次获取的 `lock.Option` 值承载；
各后端实际采纳的 option 集合不完全相同，见各后端文档。

```properties
spring.lock.demo.backend=memory
```

```go
type Demo struct {
    Locker lock.Locker `autowire:"demo"`
}
```

完整 starter 形态的示例见 [cloud/lock/examples/basic](../../cloud/lock/examples/basic/)。
