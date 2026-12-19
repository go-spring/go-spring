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
	"path/filepath"
	"runtime"
	"strings"
	"time"

	etcd "github.com/gogf/gf/contrib/registry/etcd/v2"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gclient"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gsvc"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

const (
	serviceName  = "goframe-http-naming"
	entryName    = "api"
	defaultEtcd  = "127.0.0.1:2379"
	callDeadline = 15 * time.Second
)

// registry is the etcd registry the server publishes into and the client
// resolves through; installed in init, before the server is constructed.
var registry *etcd.Registry

func init() {
	// This must run before Go-Spring constructs the server: ghttp.Server
	// captures gsvc.GetRegistry() at construction time.
	registry = etcd.New(etcdAddr())
	gsvc.SetRegistry(registry)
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
	smoke.Main(func() {
		runTest()
	}, "etcdctl --endpoints=127.0.0.1:2379 get /gsvc --prefix --keys-only")

	// smoke.Main has stopped the server, which deregisters it.
	assertDeregistered()
	smoke.AssertPortClosed("127.0.0.1:18201")
	fmt.Println("the instance is deregistered and its listener is closed after shutdown")
	fmt.Println("SMOKE OK")
}

// runTest waits until the instance is registered, then calls the service by
// name — never by address — and asserts the discovered endpoint answered.
func runTest() {
	waitRegistered(1)

	client := g.Client().Discovery(registry)
	url := "http://" + serviceName + "/hello"
	want := entryName + ":hello"
	for start := time.Now(); time.Since(start) < callDeadline; {
		body, err := get(client, url)
		if err == nil && body == want {
			fmt.Printf("%s resolved to a live endpoint: %q\n", url, body)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	smoke.Fail("service %q at %s never answered %q", serviceName, url, want)
}

// get performs one discovery-routed request and returns the trimmed body.
func get(client *gclient.Client, url string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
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

// waitRegistered blocks until the registry lists want endpoints for serviceName.
func waitRegistered(want int) {
	for start := time.Now(); time.Since(start) < callDeadline; time.Sleep(50 * time.Millisecond) {
		got := endpointCount()
		if got == want {
			fmt.Printf("registry lists %d endpoint(s) for %s\n", got, serviceName)
			return
		}
	}
	smoke.Fail("registry listed %d endpoint(s) for %s, want %d", endpointCount(), serviceName, want)
}

// assertDeregistered blocks briefly and fails if the service is still listed.
func assertDeregistered() {
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(50 * time.Millisecond) {
		if endpointCount() == 0 {
			fmt.Println("registry no longer lists", serviceName)
			return
		}
	}
	smoke.Fail("registry still lists %d endpoint(s) for %s after shutdown", endpointCount(), serviceName)
}

func endpointCount() int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	services, err := gsvc.GetRegistry().Search(ctx, gsvc.SearchInput{Name: serviceName})
	if err != nil {
		smoke.Fail("search %q: %v", serviceName, err)
	}
	count := 0
	for _, service := range services {
		count += len(service.GetEndpoints())
	}
	return count
}

// init sets the working directory to this source file's directory so
// conf/app.properties is found when the binary is started elsewhere.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		return
	}
	if err := os.Chdir(filepath.Dir(filename)); err != nil {
		panic(err)
	}
}
