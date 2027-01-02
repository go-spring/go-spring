# starter-elasticsearch

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

`starter-elasticsearch` 提供了基于官方 [go-elasticsearch](https://github.com/elastic/go-elasticsearch)
客户端的封装，方便在 Go-Spring 服务中快速集成和使用 Elasticsearch。

## 安装

```bash
go get go-spring.org/starter-elasticsearch
```

## 快速开始

### 1. 引入 `starter-elasticsearch` 包

参见 [main.go](examples/basic/main.go) 文件。

```go
import _ "go-spring.org/starter-elasticsearch"
```

### 2. 配置 Elasticsearch 实例

在项目的[配置文件](examples/basic/conf/app.properties)中添加 Elasticsearch 配置，比如：

```properties
spring.elasticsearch.docs.addresses=http://127.0.0.1:9200
```

### 3. 注入 Elasticsearch 实例

参见 [main.go](examples/basic/main.go) 文件。

```go
import StarterElasticsearch "go-spring.org/starter-elasticsearch"

type Service struct {
    ES *StarterElasticsearch.Client `autowire:"docs"` // API 树 + 生命周期，而非裸 client
}
```

### 4. 使用 Elasticsearch 实例

参见 [main.go](examples/basic/main.go) 文件。

```go
res, err := s.ES.Index("index", strings.NewReader(`{"title":"hello"}`), s.ES.Index.WithDocumentID("1"))
res, err := s.ES.Get("index", "1")
res, err := s.ES.Search(s.ES.Search.WithIndex("index"), s.ES.Search.WithBody(query))
```

## 核心功能

[main.go](examples/basic/main.go) 文件演示了以下核心 Elasticsearch 功能：

* **集群信息**：使用 `Info` 验证与集群的连通性。
* **写入文档**：使用 `Index` 存储 JSON 文档，并通过 `WithRefresh` 让其立即可被检索。
* **读取文档**：使用 `Get` 按 ID 读取文档。
* **检索文档**：使用 `Search` 配合 `match` 查询检索文档。

## 高级功能

* **支持多 Elasticsearch 实例**：`spring.elasticsearch` 前缀即实现名，因此
  `spring.elasticsearch.<name>` 下每个条目都是一个实例，在项目中使用 name 引用即可。
  没有 `backend` 判别字段。
* **支持 Elasticsearch 扩展**：可以通过实现 `Driver` 接口来扩展 Elasticsearch 功能，参见 `examples/driver/` 中的 `AnotherESDriver` 实现。
* **可观测**：starter 只负责**声明**每个请求是什么——`db.system`／`db.operation` 词表加 URL 路径，
  由传输链放到请求 context 上。所有信号由 resilience 层**发出**：唯一的 client span、
  call 级 `db.client.operation.duration` 与 attempt 级 `db.client.attempt.duration` 两个直方图、
  in-flight `db.client.active_requests` gauge，以及唯一一条 `_app_elasticsearch_access` 访问日志。
  它们都搭乘 `starter-otel` 安装的 OpenTelemetry 全局；未引入 `starter-otel` 时该全局为 no-op，
  保持零配置可选。
* **服务发现**：在实例上设置 `service-name` 后，节点地址将通过已注册的 discovery 后端解析，
  而非使用静态的 `addresses` 列表。每个解析出的 `host:port` 端点会用 `discovery-scheme`
  （默认 `http`）拼成节点地址。用 `discovery` 选择后端——没有默认后端，也没有家族级兜底；
  公司以该名字贡献一个 `discovery.Discovery` bean（例如 `examples/discovery/discovery.go`
  注册名为 `default` 的 bean）。

  ```properties
  spring.elasticsearch.disc.discovery=default
  spring.elasticsearch.disc.service-name=es-cluster
  spring.elasticsearch.disc.discovery-scheme=http
  ```

  构造期由 driver 解析一次服务，作为客户端种子并在服务没有端点时快速失败；之后每个重试轮
  都从受治理的 loadbalance chain 里挑一个存活端点，因此实例加入或离开——或整个集群的地址
  被重新发布——都无需重启即可生效。

* **连接池** — 每个实例独占自己的连接池，不使用进程级的 `http.DefaultTransport`，通过共享的 `pool` 块配置：

  ```properties
  spring.elasticsearch.docs.pool.max-active=20   # 每节点连接上限；超出的请求排队
  spring.elasticsearch.docs.pool.max-idle=10     # 每节点 keep-alive 深度；0 不驻留
  ```

  `pool.max-lifetime` 接受但不生效：net/http 按连接空闲多久（90s）退役，不看总年龄。

## 设计说明

* **启动探针是可选的。** 设 `ping=true` 时构造期跑一次 `Info` 探针，坏地址、坏证书或坏凭据都会在
  启动期暴露；健康指示器与该探针共用同一个 `HealthCheck`。默认关闭，后端尚未起来时不阻塞启动，
  连通性问题留到首次使用时暴露。
* **至少一种供给来源。** 节点列表来自 `addresses`、`cloud-id` 或 `service-name`，三者都留空则启动
  失败；`cloud-id` 与 `addresses` 同时配置时以 `cloud-id` 为准。
* **`Close` 会真正释放资源。** `Client.Close` 释放 executor、关闭客户端独占连接池的空闲连接，并关闭
  底层客户端；destroy 回调指向它。
* **自定义 `Driver` 按名逐实例选用。** starter 始终注册内置 `DefaultDriver`；`driver` 留空表示容器中
  唯一的 `Driver` bean，因此应用自己注册了 `Driver` 后须给 bean 起名，并在每个经它构建的实例上设置
  `spring.elasticsearch.<name>.driver`——留空即启动歧义报错。自定义 driver 应委托
  内置 `DefaultDriver` 以保留按实例行为。transport 包装（如 APM/OTel transport）归 driver 的
  `CreateClient`；基础 transport 保持纯 `net/http`，因此从不引入 `starter-otel` 的应用零负担。

