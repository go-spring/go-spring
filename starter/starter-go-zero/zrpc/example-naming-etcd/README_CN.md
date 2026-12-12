# starter-go-zero/zrpc Etcd 命名示例

[English](README.md) | [中文](README_CN.md)

一个 zrpc server 在服务期间把自己注册到 etcd key 上。只配置该 key 的 zrpc 客户端能解析出地址
并访问到 server。应用对解析后的调用自断言，失败时非零退出；`check.sh` 还会断言停机后 key 被注销。

## 演示什么

**1. 注册是原生的，由 `OptionsFunc` 打开。** starter 只绑定 `addr` 和 `name`；
`RpcServerConf.Etcd` 是原生注册中心字段：

```go
gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
	return func(_ StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
		conf.Etcd = discov.EtcdConf{
			Hosts: []string{"127.0.0.1:2379"},
			Key:   "greet-rpc",
		}
		return nil, nil
	}
})
```

`Hosts` 和 `Key` 都设置后，zrpc 构建 etcd 支撑的 server：接受调用前发布地址（并保持 lease），
停机时注销 lease。不涉及 starter 键和额外代码。

**2. 一个 key，一个地址。** server 监听并注册 `127.0.0.1:8081`；客户端只写 key：

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.name=greet-rpc
```

真实部署通常监听 `0.0.0.0`，由 zrpc 用内网 IP 替换。

**3. 客户端按 key 解析。** `zrpc.RpcClientConf.Etcd`（或 `NewEtcdClientConf` 助手）构造
`etcd://` target；客户端配置里没有 endpoints：

```go
cli, err := zrpc.NewClient(zrpc.RpcClientConf{
	Etcd:         discov.EtcdConf{Hosts: []string{"127.0.0.1:2379"}, Key: "greet-rpc"},
	Timeout:      3000,
	NonBlock:     true,
	BalancerName: "round_robin",
})
```

**4. 不需要 protoc。** 服务用手写 `grpc.ServiceDesc` 声明，形状与生成代码一致，消息用
well-known 的 `google.protobuf.StringValue`。

**5. etcd 来自 docker-compose。** `check.sh` 启动固定版本
`quay.io/coreos/etcd:v3.5.17`（带 healthcheck），等待 `127.0.0.1:2379`，在宿主机上跑示例，
退出时清理 compose 项目。进程退出后还会检查 key 下已无残留。

## 配置

| Key | 值 |
| --- | --- |
| `spring.go-zero-zrpc.addr` | `127.0.0.1:8081` |
| `spring.go-zero-zrpc.name` | `greet-rpc` |
| `RpcServerConf.Etcd.Hosts` | `127.0.0.1:2379`（在 OptionsFunc 中设置） |
| `RpcServerConf.Etcd.Key` | `greet-rpc`（在 OptionsFunc 中设置） |

## 手工验证

终端 1，启动 etcd 并保持 server 运行：

```bash
docker compose up -d etcd
go run . -manual
```

终端 2：

```bash
# etcd key 上有在线 server 的地址
docker exec starter-go-zero-naming-etcd etcdctl get --prefix greet-rpc

# 生成的客户端 stub 会用同一个 key；这里用 grpcurl 直连地址
grpcurl -plaintext -d '{"value":"world"}' 127.0.0.1:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

按 `Ctrl+C` 停止 server，再 `docker compose down -v`。停机后 key 已消失。

## 冒烟测试

```bash
GOWORK=off ./check.sh
```

`check.sh` 引入 `scripts/smoke/lib.sh`，要求 docker，启动 etcd，等待端口，然后运行示例。应用
用 etcd key 构造客户端，反复调用直到 server 应答；拿不到就非零退出。优雅停机后脚本断言 key
已注销。退出码 0 表示通过；没有 docker 时脚本告警并跳过。

## 边界

单实例命名只证明注册、按名解析和注销。多实例负载均衡需要多个进程注册到同一个 key；那时客户端的
`round_robin` 平衡器会把调用分散到它们之间。
