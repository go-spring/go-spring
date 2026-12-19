// Command example is starter-kitex's generic-call example: the server is the
// ordinary thrift one from examples/basic — one generated Echo service on the
// server the starter builds — while the client has NO generated stubs. It
// parses idl/echo.thrift at runtime, wraps it in Kitex's JSON<->Thrift codec,
// and invokes the service by method name with a JSON body. The wire bytes are
// the same TTHeader/Thrift either way, so the generic client dials the plain
// server and the server needs no "generic" setup of its own.
//
// The app self-asserts one generic call against the in-process server and
// exits non-zero on failure.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/client/genericclient"
	"github.com/cloudwego/kitex/pkg/generic"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/examples/generic/kitex_gen/echo"
	"go-spring.org/starter-kitex/examples/generic/kitex_gen/echo/echoservice"
)

const (
	addr     = "127.0.0.1:8895"
	name     = "echo-generic"
	idlPath  = "idl/echo.thrift"
	wantBody = "Hello, generic Kitex!"
)

func init() {
	// The Server bean registers the generated thrift service — the same
	// server shape as examples/basic.
	gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")
}

// apiServer registers this example's services on a server built by NewInstance.
// The generic client is wire-compatible with this plain server, so the server
// side carries nothing generic-specific.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}

// EchoServiceImpl implements the thrift-generated EchoService.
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
	}, "The server listens on :8895; follow the README commands in another terminal.")
}

// runTest builds a generic client from the IDL file and calls Echo by name.
func runTest() {
	// Parse the IDL from disk. This replaces the code-generation step: no Go
	// structs are produced, but the codec learns the shape of every method and
	// struct in the file.
	p, err := generic.NewThriftFileProvider(idlPath)
	if err != nil {
		smoke.Fail("load thrift IDL %s: %v", idlPath, err)
	}
	// Wrap the parsed IDL in a JSON<->Thrift codec.
	g, err := generic.JSONThriftGeneric(p)
	if err != nil {
		smoke.Fail("build json-thrift generic codec: %v", err)
	}
	cli, err := genericclient.NewClient(name, g, client.WithHostPorts(addr))
	if err != nil {
		smoke.Fail("create generic client: %v", err)
	}

	// Invoke by method name with a JSON body — the flat request struct as JSON.
	reqJSON := fmt.Sprintf(`{"message":%q}`, wantBody)
	respJSON, err := call(context.Background(), cli, "Echo", reqJSON)
	if err != nil {
		smoke.Fail("generic call Echo: %v", err)
	}
	var parsed struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(respJSON), &parsed); err != nil {
		smoke.Fail("parse response JSON %q: %v", respJSON, err)
	}
	if parsed.Message != wantBody {
		smoke.Fail("generic echo: got %q want %q", parsed.Message, wantBody)
	}
	fmt.Printf("generic call returned JSON: %s\n", respJSON)
}

// call retries until the server is listening; Kitex binds inside Run, so the
// first call can race the readiness signal.
func call(ctx context.Context, cli genericclient.Client, method, reqJSON string) (string, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := cli.GenericCall(ctx, method, reqJSON)
		if err == nil {
			s, ok := resp.(string)
			if !ok {
				return "", fmt.Errorf("unexpected response type %T: %v", resp, resp)
			}
			return s, nil
		}
		if time.Now().After(deadline) {
			return "", err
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
