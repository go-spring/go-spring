#!/usr/bin/env bash
#
# 仓库内所有 Docker 镜像的批量拉取命令（共 42 个）
# 由 scripts/collect-images.sh 自动生成，请勿手工编辑。
# 用法：bash scripts/pull-all-images.sh

docker pull apache/iotdb:2.0.10-standalone
docker pull apache/rocketmq:5.3.1
docker pull apache/seata-server:2.1.0
docker pull apachepulsar/pulsar:3.2.0
docker pull bitnami/etcd:3.5
docker pull bitnami/kafka:3.7
docker pull cassandra:5.0
docker pull clickhouse/clickhouse-server:24
docker pull docker.elastic.co/elasticsearch/elasticsearch:8.15.0
docker pull docker.elastic.co/kibana/kibana:8.15.0
docker pull eclipse-mosquitto:2
docker pull gcr.io/distroless/static-debian12:nonroot
docker pull golang:1.27
docker pull grafana/grafana:11.2.0
docker pull grafana/loki:3.1.1
docker pull grafana/promtail:3.1.1
docker pull grafana/tempo:2.6.0
docker pull hashicorp/consul:1.21.5
docker pull hashicorp/vault:1.16
docker pull jaegertracing/all-in-one:1.76.0
docker pull mailhog/mailhog:latest
docker pull mcr.microsoft.com/mssql/server:2022-latest
docker pull milvusdb/milvus:v2.4.2
docker pull minio/mc:RELEASE.2024-08-13T05-33-17Z
docker pull minio/minio:RELEASE.2024-08-17T01-24-54Z
docker pull mongo:7
docker pull mysql:8
docker pull nacos/nacos-server:v2.4.3
docker pull nats:2.10
docker pull neo4j:5
docker pull nginx:alpine
docker pull otel/opentelemetry-collector-contrib:0.109.0
docker pull otel/opentelemetry-collector:latest
docker pull polarismesh/polaris-server:v1.19.0-alpha.0-main
docker pull polarismesh/polaris-standalone:v1.17.2
docker pull postgres:16
docker pull prom/prometheus:v2.54.1
docker pull quay.io/coreos/etcd:v3.5.17
docker pull rabbitmq:3-management
docker pull redis:7
docker pull tdengine/tdengine:3.3.6.0
docker pull zookeeper:3.9
