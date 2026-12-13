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

// Command wait-nacos blocks until Nacos can serve config reads/writes through
// its gRPC channel.
//
// Nacos 2.x answers its HTTP health endpoint before the gRPC channel (8848+1000)
// is ready. The Go SDK's start-up connect makes only a few attempts, a few
// milliseconds apart, and gives up; dubbo-go then skips whatever it was
// fetching (metadata mapping, config-center contents) without retrying. Waiting
// for HTTP readiness is therefore not enough — this probe publishes and reads a
// canary through the same SDK and channel dubbo-go uses.
//
// Usage: wait-nacos [host:port], defaulting to 127.0.0.1:8848. Exits non-zero
// if the channel is not ready within 120s.
package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

const (
	canaryDataID = "go-spring-wait-nacos"
	canaryGroup  = "dubbo"
	canaryValue  = "ok"
)

func main() {
	addr := "127.0.0.1:8848"
	if len(os.Args) > 1 {
		addr = os.Args[1]
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		fail("parse " + addr + ": " + err.Error())
	}
	port, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		fail("parse port " + portStr + ": " + err.Error())
	}

	tmp := filepath.Join(os.TempDir(), "nacos-wait-nacos")
	cli, err := clients.NewConfigClient(vo.NacosClientParam{
		ClientConfig: &constant.ClientConfig{
			TimeoutMs: 2000,
			CacheDir:  filepath.Join(tmp, "cache"),
			LogDir:    filepath.Join(tmp, "log"),
			LogLevel:  "error",
		},
		ServerConfigs: []constant.ServerConfig{{IpAddr: host, Port: port}},
	})
	if err != nil {
		fail("create nacos client: " + err.Error())
	}

	deadline := time.Now().Add(120 * time.Second)
	var lastErr error
	for {
		ok, err := cli.PublishConfig(vo.ConfigParam{
			DataId: canaryDataID, Group: canaryGroup, Content: canaryValue,
		})
		if err == nil && ok {
			content, err := cli.GetConfig(vo.ConfigParam{DataId: canaryDataID, Group: canaryGroup})
			if err == nil && content == canaryValue {
				fmt.Println("nacos config channel ready")
				return
			}
			lastErr = err
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			fail(fmt.Sprintf("nacos config channel not ready within 120s: %v", lastErr))
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "ERROR: "+msg)
	os.Exit(1)
}
