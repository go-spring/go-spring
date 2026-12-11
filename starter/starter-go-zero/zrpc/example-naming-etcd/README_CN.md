# starter-go-zero/zrpc etcd 命名示例

[English](README.md) | [中文](README_CN.md)

两个 zrpc 实例在服务期间把自己发布到同一个 etcd key 下。只配置了这个 key 的 zrpc 客户端能解析
出两个地址并都调用到。应用通过 `x-instance` 响应头自断言两个实例都被命中，失败以非零码退出。

## 它讲了什么

**1. 注册是原生的，由 Driver 打开。** starter 只绑定 `driver`、`addr` 和 `name`；
`RpcServerConf.Etcd` 是原生的注册字段。替换式 Driver 在建 server 之前把它填好：

```go
conf := c.RpcServerConf()
conf.Etcd = discov.EtcdConf{
	Hosts: []string{"127.0.0.1:2379"},
	Key:   "greet-rpc",
}

svr, err := zrpc.NewServer(conf, func(s *grpc.Server) {
	s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.greeter})
})
```

当 `Hosts` 和 `Key` 都非空时，zrpc 建出带 etcd 的 server：它在开始接收调用之前发布本实例
（并对 key 保活），停机时撤销注册。这不需要 starter 提供键，也不需要额外代码。

**2. 一个 key，两个实例。** 两个配置条目用同一个 `Key`，于是 etcd 的 `greet-rpc/*` 下有两个
值，各对应一个 lease。客户端只写 key：

```properties
spring.go-zero-zrpc.api.driver=namingDriver
spring.go-zero-zrpc.api.addr=127.0.0.1:8081
spring.go-zero-zrpc.api.name=greet-rpc

spring.go-zero-zrpc.admin.driver=namingDriver
spring.go-zero-zrpc.admin.addr=127.0.0.1:8082
spring.go-zero-zrpc.admin.name=greet-rpc
```

实例监听 `127.0.0.1`，注册的也正是该地址，因为 zrpc 把 `ListenOn` 当作注册值。真实部署通常监听
`0.0.0.0`，由 zrpc 替换成内网 IP。

**3. 客户端按 key 解析。** `zrpc.RpcClientConf.Etcd`（或 `NewEtcdClientConf` 辅助函数）会构造
`etcd://` target；客户端配置里没有任何 endpoints：

```go
cli, err := zrpc.NewClient(zrpc.RpcClientConf{
	Etcd:         discov.EtcdConf{Hosts: []string{"127.0.0.1:2379"}, Key: "greet-rpc"},
	Timeout:      3000,
	NonBlock:     true,
	BalancerName: "round_robin",
})
```

`round_robin` 让两个已注册地址轮流接收调用，几次调用就能覆盖两者。unary 拦截器把实例名写进
`x-instance`；应用按实例计数，要求两者都非零。

**4. 没有 protoc 步骤。** 服务用手写的 `grpc.ServiceDesc` 声明——和生成代码同一形状——消息用
well-known 的 `google.protobuf.StringValue`。

**5. etcd 来自 docker-compose。** `check.sh` 启动固定版本 `quay.io/coreos/etcd:v3.5.17`
（带 healthcheck），等待 `127.0.0.1:2379`，在宿主机运行示例，退出时拆除 compose 项目。

## 配置

| 键 | 值 |
| --- | --- |
| `spring.go-zero-zrpc.api.addr` | `127.0.0.1:8081` |
| `spring.go-zero-zrpc.admin.addr` | `127.0.0.1:8082` |
| `spring.go-zero-zrpc.*.driver` | `namingDriver` |
| `spring.go-zero-zrpc.*.name` | `greet-rpc` |
| `RpcServerConf.Etcd.Hosts` | `127.0.0.1:2379`（在 Driver 中设置） |
| `RpcServerConf.Etcd.Key` | `greet-rpc`（在 Driver 中设置） |

## 手动测试

终端 1，启动 etcd 并保持两个实例运行：

```bash
docker compose up -d etcd
go run . -manual
```

终端 2：

```bash
# etcd key 下每个存活实例一条记录
docker exec starter-go-zero-naming-etcd etcdctl get --prefix greet-rpc

# 生成的客户端桩会用同一个 key；这里用 grpcurl 直接打一个地址
grpcurl -plaintext -d '{"value":"world"}' 127.0.0.1:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

按 `Ctrl+C` 停止 server，然后 `docker compose down -v`。

## 冒烟测试

```bash
GOWORK=off ./check.sh
```

`check.sh` source `scripts/smoke/lib.sh`，要求 docker，启动 etcd，等待端口，然后运行示例。应用
用 etcd key 建客户端，反复调用直到两个实例都回答过；任何一个缺失都以非零码退出。退出码 0 表示
通过；没有 docker 时脚本打印警告后跳过。退出时会移除 compose 项目。
