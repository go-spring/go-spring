// Command example is starter-kitex's protobuf example: one server configured
// under ${spring.kitex}, serving one Echo service generated from a protobuf
// IDL. Because the service is defined in protobuf, the single port serves both
// protobuf transports at once — KitexProtobuf (Kitex's own payload over
// TTHeader, the default) and gRPC (protobuf over HTTP/2) — the server sniffs
// each connection and dispatches accordingly, and the client picks the wire
// protocol per call with client.WithTransportProtocol. The application
// contributes one Server bean that registers the service on the server the
// starter builds.
//
// The app self-asserts one real call over each transport and exits non-zero on
// failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/transport"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/examples/protobuf/kitex_gen/echo"
	"go-spring.org/starter-kitex/examples/protobuf/kitex_gen/echo/echoservice"
)

const (
	addr = "127.0.0.1:8894"
	name = "echo-protobuf"
)

func init() {
	gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")
}

// apiServer registers this example's services on a server built by NewInstance.
// The protobuf codegen needs no extra native option — the server sniffs the
// transport per connection.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}

// EchoServiceImpl implements the protobuf-generated EchoService.
type EchoServiceImpl struct{}

// Echo returns the request message unchanged, so the client has a
// deterministic value to assert on.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: req.Message}, nil
}

func main() {
	smoke.Main(func() {
		runTest()
		fmt.Println("SMOKE OK")
	}, "The server listens on :8894; follow the README commands in another terminal.")
}

// runTest calls the server once over each protobuf transport and asserts both
// answer, proving one generated server speaks both protocols.
func runTest() {
	ctx := context.Background()
	want := "Hello, Kitex!"

	for _, tc := range []struct {
		label string
		opts  []client.Option
	}{
		{label: "KitexProtobuf"}, // the default when no transport protocol is set
		{label: "gRPC", opts: []client.Option{client.WithTransportProtocol(transport.GRPC)}},
	} {
		opts := append([]client.Option{client.WithHostPorts(addr)}, tc.opts...)
		cli, err := echoservice.NewClient(name, opts...)
		if err != nil {
			smoke.Fail("%s: create client: %v", tc.label, err)
		}
		resp, err := call(ctx, cli, want)
		if err != nil {
			smoke.Fail("%s: call Echo: %v", tc.label, err)
		}
		if resp.Message != want {
			smoke.Fail("%s: echo: got %q want %q", tc.label, resp.Message, want)
		}
		fmt.Printf("[%s] response: %s\n", tc.label, resp.Message)
	}
}

// call retries until the server is listening; Kitex binds inside Run, so the
// first call can race the readiness signal.
func call(ctx context.Context, cli echoservice.Client, msg string) (*echo.EchoResponse, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := cli.Echo(ctx, &echo.EchoRequest{Message: msg})
		if err == nil || time.Now().After(deadline) {
			return resp, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
