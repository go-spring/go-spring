# starter-go-zero/zrpc etcd 服务发现示例

[English](README.md) | [中文](README_CN.md)

一个 zrpc server 在服务期间把自己注册到 etcd key 下。etcd 注册是原生
`RpcServerConf` 字段，因此写在 `conf/greet.yaml`，既不是 starter key，也不是
`Server` bean 里的代码：

```yaml
Etcd:
  Hosts:
    - 127.0.0.1:2379
  Key: greet-rpc
```

只配置 key 的 `zrpc.RpcClientConf` 能解析出地址并访问 server。

## 自断言内容

- 客户端只配置 etcd key 时也能访问 server；
- 进程关闭后，`check.sh` 断言 `greet-rpc` 下不再有注册项，因为 zrpc 会撤销
  lease。

示例需要 etcd。`check.sh` 用示例的 `docker-compose.yml` 启动它；没有 docker 时
优雅跳过。

## 冒烟测试

```bash
./check.sh
```
