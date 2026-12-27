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

// Command example is the goframe/http naming example: one HTTP entry registers
// its service name into etcd, and a gclient resolves that name to the instance
// without knowing its address.
//
// Three things have to line up:
//
//  1. The registry is set before the server is constructed. ghttp snapshots
//     gsvc.GetRegistry() when the server is built, so a registry installed
//     afterwards is never seen.
//  2. The entry's spring.goframe-http.<name>.name is the service name it
//     registers and the client asks for. It is also the ghttp server name,
//     which goframe keeps in one process-wide registry — so for HTTP a
//     service name identifies one server per process: scale by running more
//     processes that register the same name, not by adding entries.
//  3. The client is a gclient with Discovery: in its discovery middleware the
//     URL's host is a service name, not a network host, and the registry turns
//     it into one of the live endpoints.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	etcd "github.com/gogf/gf/contrib/registry/etcd/v2"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gclient"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gsvc"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
	"go-spring.org/starter-goframe/registry"
)

const (
	serviceName  = "goframe-http-naming"
	entryName    = "api"
	defaultEtcd  = "127.0.0.1:2379"
	callDeadline = 15 * time.Second
)

// etcdRegistry is the etcd registry the server publishes into and the client
// resolves through; installed in init, before the server is constructed.
var etcdRegistry *etcd.Registry

func init() {
	// This must run before Go-Spring constructs the server: ghttp.Server
	// captures gsvc.GetRegistry() at construction time.
	etcdRegistry = etcd.New(etcdAddr())
	gsvc.SetRegistry(etcdRegistry)
}

func etcdAddr() string {
	if addr := os.Getenv("ETCD_ADDR"); addr != "" {
		return addr
	}
	return defaultEtcd
}

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.goframe-http.api).
	// The name it is handed is opaque — used here only as a label in the
	// response.
	gs.Provide(func() StarterGoFrameHTTP.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGoFrameHTTP.Config,
	runtime *inbound.Runtime) (*StarterGoFrameHTTP.Instance, error) {
	s, err := StarterGoFrameHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.HTTP.Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Writeln(name + ":hello")
		})
	})
	return s, nil
}

func main() {
	smoke.Run(runTest)

	// smoke.Run has stopped the server, which deregisters it.
	registry.AssertDeregistered(serviceName)
	smoke.AssertPortClosed("127.0.0.1:18201")
	fmt.Println("the instance is deregistered and its listener is closed after shutdown")
}

// runTest waits until the instance is registered, then calls the service by
// name — never by address — and asserts the discovered endpoint answered.
func runTest(ctx context.Context) {
	registry.WaitRegistered(serviceName, 1, callDeadline)

	client := g.Client().Discovery(etcdRegistry)
	url := "http://" + serviceName + "/hello"
	want := entryName + ":hello"
	smoke.Until(func() bool {
		body, err := get(ctx, client, url)
		return err == nil && body == want
	}, callDeadline, fmt.Sprintf("service %q at %s to answer %q", serviceName, url, want))
	fmt.Printf("%s resolved to a live endpoint: %q\n", url, want)
}

// get performs one discovery-routed request and returns the trimmed body.
func get(ctx context.Context, client *gclient.Client, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	resp, err := client.Get(ctx, url)
	if err != nil {
		return "", err
	}
	defer resp.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(body)), nil
}
