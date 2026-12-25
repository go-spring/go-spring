# starter-lock-redis Example

演示 starter-lock-redis 的 Redis 分布式锁。

## 功能验证

示例会对真实 Redis 逐项自校验，任一失败即以非 0 退出：

1. **TryAcquire**：空闲 key 获取成功并返回 fencing token
2. **锁竞争**：第二次 TryAcquire 返回 `ok=false`
3. **锁释放**：Unlock 释放 key、关闭 `Lost()`，随后可重新获取
4. **阻塞 Acquire**：空闲 key 上立即返回
5. **key 前缀隔离**：不同前缀的两个 locker 互不竞争
6. **幂等 Unlock**：第二次 Unlock 是空操作
7. **token fencing**：TTL 过期并被接管后，旧持有者 Unlock 返回 `ErrNotHeld`，且不删除新持有者的 key
8. **续租**：续租间隔短于 TTL 时，持锁可跨越多个 TTL
9. **丢锁信号**：外部删除 key 后 `Lost()` 关闭
10. **竞争下的阻塞 Acquire**：持有者释放后成功获取
11. **并发 TryAcquire**：16 个竞争者恰好一个赢

> 需要 Redis 服务运行。`check.sh` 通过 docker compose 启动 Redis。
> 所有 key 都带运行时间戳命名空间，并在结束时删除。

## 手动验证

```bash
cd starter-lock-redis/examples/basic/docker-compose.yml
go run . -manual
```

预期输出：
```
Feature 1 OK: acquired starter-lock-redis:example:run-...-demo token= ...
Feature 2 OK: contention observed
...
Feature 11 OK: concurrent TryAcquire has exactly one winner
starter-lock-redis smoke test passed
```

需要先启动 Redis：
```bash
# 启动 Redis
docker compose up -d

# 运行示例（manual 模式，保持运行）
go run . -manual
```

服务保持运行，可以用对应 CLI 工具验证。`Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Redis，运行自校验示例，要求输出
`starter-lock-redis smoke test passed` 且退出码 0。它覆盖真实 Redis 行为（竞争、前缀隔离、
fencing、续租、丢锁信号、并发）；父模块的 `go test ./...` 只覆盖 observe 包装契约，不需要 Redis。
