# starter-governance-sentinel 示例

演示融合路径：sentinel-golang 作为 resilience 引擎的**限流算法**被选中。

## 展示内容

- 容器完成接线：ratelimit 包提供共享的 `ratelimit.Factory`，
  starter-governance-sentinel 提供 `ratelimit.Provider` bean，
  resilience 包基于收集到的 provider 提供 `resilience.Manager`。
- 策略用 `limiter: sentinel:flow` 指定算法；调用仍然走 resilience 引擎，
  所以拒绝是引擎的中立 `ErrRateLimited`，不会把 sentinel 的错误泄露出去。
- 预算 2/s：连续三次请求放行两次、拒绝一次。

## 运行

```bash
cd starter/starter-governance-sentinel/examples/basic
go run .
```

预期输出包含：

```
sentinel limiter: 2 admitted, 1 rate-limited (budget 2/s)
SMOKE OK
```

## 冒烟测试

```bash
./check.sh
```

退出码 0 即通过。
