# starter-redigo - Redis 集成 (redigo)

> redigo 是另一个流行的 Redis Go 客户端。

## 安装

```go
import _ "go-spring.org/starter-redigo"
```

## 配置

```properties
# Redis 服务器地址 (必填)
redis.addr=localhost:6379

# 密码 (可选，默认为空)
redis.password=

# 数据库编号 (默认 0)
redis.db=0
```

## 使用

在需要使用的地方注入 `redigo.Conn` 或者 `redigo.Pool`：

```go
package app

import (
	"github.com/gomodule/redigo/redis"
)

type CacheService struct {
	pool *redis.Pool `autowire:""`
}
```


## 为什么只保留 redigo driver

早期版本还提供过 `starter-go-redis`（封装 `redis/go-redis`），现已移除：该 client 的结构是「一个地址 + 一个池」，无法表达本框架治理层要求的逐轮、按端点寻址与集中池控制；且从 go-redis v9.17 起，其拨号路径会替换调用方 context，staged 端点与 connect 预算都到不了拨号。Redis 访问统一走 `starter-redigo`（我们的连接池 + redigo 协议层）。
