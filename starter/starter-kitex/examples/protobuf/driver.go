package main

import (
	"context"

	StarterKitex "go-spring.org/starter-kitex"
	"go-spring.org/starter-kitex/examples/protobuf/kitex_gen/echo/echoservice"
)

// apiDriver is the application's Driver: the standard assembly from
// StarterKitex.NewServer, then the generated service registered on it. The
// protobuf codegen needs no extra native option — the server sniffs the
// transport per connection.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	srv, err := StarterKitex.NewServer(c)
	if err != nil {
		return nil, err
	}
	if err := echoservice.RegisterService(srv.Server(), &EchoServiceImpl{}); err != nil {
		return nil, err
	}
	return srv, nil
}
