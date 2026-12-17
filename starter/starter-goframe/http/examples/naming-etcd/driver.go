package main

import (
	"context"

	"github.com/gogf/gf/v2/net/ghttp"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

// appDriver is the example's Driver: the standard assembly from the bundled
// DefaultDriver, then this example's route on it. The entry name is opaque to
// a driver — it may label with it, never branch on it — and here it goes into
// every response, so the caller can tell the discovered endpoint answered.
type appDriver struct{}

func (appDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	s, err := StarterGoFrameHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Writeln(name + ":hello")
		})
	})
	return s, nil
}
