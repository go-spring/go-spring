# starter-session-redis Example

演示 starter-session-redis 的 Redis Session 管理。

## 功能验证

- **跨副本共享**：副本 A 写入 session，副本 B 读取（共享 Redis 存储）
- **Key 布局与 TTL**：key 为 `<key-prefix><id>`，其 TTL 即空闲超时
- **Key-Prefix 隔离**：共享同一 Redis、不同前缀的第二个 store 看不到该 session
- **Session 轮换**：登录轮换 id，旧 key 被删除
- **空闲过期**：空闲 session 由 Redis 自身过期
- **Store 契约**：读取未知 id、删除不存在的 key 都不算错误

> 需要 Redis 服务运行。`check.sh` 通过 docker compose 启动 Redis。
> 单测（starter 根目录 `go test ./...`）只覆盖接线；本 example 才是真实 Redis 的证明。

## 手动验证

需要先启动 Redis：
```bash
# 启动 Redis
docker compose up -d
```

不带 `-manual` 运行自测：
```bash
cd starter/experimental/starter-session-redis/examples/basic
go run .
```

预期输出（`go run .`，不带 `-manual`）：
```
A wrote session, cookie= ...
B read "alice" from the shared store: OK
Key layout, Redis TTL and key-prefix isolation: OK
Session id rotated on login, old id destroyed: OK
Session expired after idle timeout: OK
Store miss and idempotent delete: OK
starter-session-redis smoke test passed
```

手动 curl 验证：
```bash
# 终端 1：启动服务
cd starter/experimental/starter-session-redis/examples/basic
go run . -manual

# 终端 2：A 写入 session
curl -c /tmp/cookie http://127.0.0.1:9090/a/set?user=alice
# -> ok

# 终端 2：B 读取 session（共享 Redis）
curl -b /tmp/cookie http://127.0.0.1:9090/b/get
# -> alice
```

带 `-manual` 时自测被跳过，HTTP 服务保持运行；按 Ctrl+C 退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Redis，运行自校验示例，只有打印成功标记才退出 0。
这一层验证真实 Redis 行为；starter 根目录的 `go test ./...` 用替身覆盖接线/契约，
不需要 Redis。
