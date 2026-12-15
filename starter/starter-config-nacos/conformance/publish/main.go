/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// Command publish seeds a Nacos config through the SDK's gRPC publish path.
// It is the config probe's companion for manual edge-case runs (invalid
// content, delete, restart) on both Nacos 2.x and 3.x.
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

func main() {
	args := os.Args[1:]
	// --namespace selects the Nacos namespace id; empty (the default) is the
	// public namespace, matching the config provider's default.
	namespace := ""
	if len(args) >= 2 && args[0] == "--namespace" {
		namespace = args[1]
		args = args[2:]
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: publish [--namespace <id>] <dataId> <content> | delete [--namespace <id>] <dataId>")
		os.Exit(2)
	}
	cc := constant.ClientConfig{
		NamespaceId:         namespace,
		TimeoutMs:           5000,
		NotLoadCacheAtStart: true,
	}
	sc := []constant.ServerConfig{{
		IpAddr:      "127.0.0.1",
		Port:        8848,
		ContextPath: "/nacos",
	}}
	cli, err := clients.NewConfigClient(vo.NacosClientParam{
		ClientConfig:  &cc,
		ServerConfigs: sc,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "client:", err)
		os.Exit(1)
	}
	var ok bool
	switch {
	case len(args) == 2 && args[0] == "delete":
		ok, err = untilConnected(func() (bool, error) {
			return cli.DeleteConfig(vo.ConfigParam{
				DataId: args[1],
				Group:  "DEFAULT_GROUP",
			})
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "delete:", err)
			os.Exit(1)
		}
		fmt.Println("deleted:", ok)
	case len(args) == 2:
		ok, err = untilConnected(func() (bool, error) {
			return cli.PublishConfig(vo.ConfigParam{
				DataId:  args[0],
				Group:   "DEFAULT_GROUP",
				Content: args[1],
			})
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "publish:", err)
			os.Exit(1)
		}
		fmt.Println("published:", ok)
	default:
		fmt.Fprintln(os.Stderr, "usage: publish [--namespace <id>] <dataId> <content> | delete [--namespace <id>] <dataId>")
		os.Exit(2)
	}
}

// untilConnected calls op, retrying while it fails, for up to 20s. The SDK's
// gRPC client is created asynchronously: right after NewConfigClient returns,
// a call fails with "client not connected, current status:STARTING", which
// conformance/check.sh hits when it publishes as soon as Nacos accepts HTTP.
func untilConnected(op func() (bool, error)) (bool, error) {
	deadline := time.Now().Add(20 * time.Second)
	for {
		ok, err := op()
		if err == nil || !time.Now().Before(deadline) {
			return ok, err
		}
		time.Sleep(200 * time.Millisecond)
	}
}
