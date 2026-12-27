# starter-governance-etcd 示例

演示 starter-governance-etcd 的 etcd 治理规则源。

## 功能验证

- **冷加载**：启动时从专属 etcd key 读取规则文档，种下初始治理策略
- **规则热推送**：向该 key 发布新文档，watch 流实时送达、策略即时翻转——无需重启，也不触发应用级属性刷新
- **调用方绑 key 亲和**：发布 `consistent_hash`，用 `chain.WithOptions` 在调用 context 上绑 `HashKey`，同 key 稳定落同一端点；不绑 key 的调用退化为轮询
- **治理隔离**：规则文档归治理中心自有，启用治理不会开启应用配置热更新

> 需要 `127.0.0.1:2379` 上的 etcd——`docker-compose.yml` 可一键拉起（冒烟脚本会自动做）。

## 手动验证

```bash
cd starter/starter-governance-etcd/examples/basic
docker compose up -d
go run . -manual
```

应用保持运行，每秒打印一次当前生效的策略：

```
policy: enabled=true timeout=100ms retries=2
```

另开一个终端，发布新文档，观察策略翻转为 900ms：

```bash
docker exec starter-governance-etcd etcdctl put /gs-govern-demo.yaml 'spring:
  governance:
    enabled: true
    client:
      enabled: true
      resilience:
        timeout: 900ms
      max-retries: 2'
# 打印: policy: enabled=true timeout=900ms retries=2
```

`Ctrl+C` 停止应用；`docker compose down -v` 回收 etcd。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 用 docker compose 拉起 etcd 后运行示例（不带 `-manual`）：种下 round_robin
文档、断言冷加载、推送 least_conn 并验证翻转，再推送 consistent_hash 并验证同 key 亲和、
不绑 key 仍能选出端点，退出码 0 即通过。
