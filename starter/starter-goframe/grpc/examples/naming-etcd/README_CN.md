# starter-goframe/gRPC Naming (etcd)

[English](README.md) | [中文](README_CN.md)

两个 gRPC 条目把同一服务名注册进 etcd，客户端无需知道任何地址即可解析到两个实例。

## 展示内容

**1. 注册中心在构造前设置。** `grpcx.Server.New` 会快照 `gsvc.GetRegistry()`，
因此示例在 `init` 中安装 etcd 注册中心。`grpcx.Resolver.Register` 用同一个注册
中心重新注册解析器。

**2. 服务名来自配置。** 两个条目设置相同的 `spring.goframe-grpc.<name>.name`；
它们注册的、客户端请求的都是这个名字。

**3. 实例身份来自条目名。** 由 `spring.goframe-grpc.default-driver` 选中的那一个 `Driver` 收到
`instance-a` / `instance-b` 并把名字当标签回显（driver 对 name 只能这么用），证明两个端点都应答过。

**4. 停机时注销。** 示例断言容器停止后两个键都不存在且两个监听器都已关闭。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-grpc.default-driver=app

spring.goframe-grpc.instance-a.addr=127.0.0.1:18101
spring.goframe-grpc.instance-a.name=goframe-grpc-naming
spring.goframe-grpc.instance-b.addr=127.0.0.1:18102
spring.goframe-grpc.instance-b.name=goframe-grpc-naming
```

`ETCD_ADDR` 可覆盖默认的 `127.0.0.1:2379`。

## 手动测试

先启动 etcd：

```bash
docker compose up -d etcd
go run . -manual
```

另一个终端观察注册中心：

```bash
etcdctl --endpoints=127.0.0.1:2379 get /gsvc --prefix --keys-only
```

按 `Ctrl+C` 后，用 `docker compose down -v` 停止 etcd。

## 冒烟测试

```bash
./check.sh
```

脚本用 docker compose 启动 etcd（docker 不可用时优雅跳过），运行示例真实的
注册/解析断言，要求出现 `SMOKE OK`，并检查 SIGTERM 后两个端口都已释放。这是
本 starter 中唯一需要外部服务的示例。
