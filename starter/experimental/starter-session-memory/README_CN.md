# starter-session-memory

[English](README.md) | [中文](README_CN.md)

`starter-session-memory` 把 [session.Memory](../../../cloud/experimental/session/)
接入 Go-Spring,使用共享的 `spring.session` 前缀,让应用在零外部依赖的前提下按
生产后端的方式接线——配置 key、bean 注入都一样。适合本地开发、演示和对会话相关
代码做测试。

**不用于生产多副本部署**:会话只存在于一个进程里,副本之间不共享。导入它等于
声明这个部署只跑单实例;需要共享会话时改为空白导入
[starter-session-redis](../starter-session-redis/)。

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `backend` | 必填 | 必须是 `memory`,starter 靠它认领条目。 |
| `clean-interval` | `0` | 后台清扫过期会话的间隔。`0` 表示只做惰性回收:过期会话在下一次带着它的 id 到来时被清掉。 |

```properties
spring.session.main.backend=memory
spring.session.main.clean-interval=1m
```

bean 名就是实例名,导出为 `session.SessionStore`;应用按接口注入,再交给
`session.Manager`:

```go
type Web struct {
    Store session.SessionStore `autowire:"main"`
}
```

把这个实例切到 Redis 只需 `backend=redis` 加上该后端自己的 key(`client`、
`key-prefix`),再空白导入 starter-session-redis。

完整的、按 starter 形状写的演示见
[cloud/experimental/session/examples/basic](../../../cloud/experimental/session/examples/basic/)。
