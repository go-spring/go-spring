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

package main

import (
	"context"
	"io"

	"github.com/cloudwego/hertz/pkg/app"
	StarterHertz "go-spring.org/starter-hertz"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterHertz.Config) (*StarterHertz.Server, error) {
	s, err := StarterHertz.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.Hertz().GET("/ticks", func(_ context.Context, c *app.RequestContext) {
		count, ok := tickCount(c)
		if !ok {
			return
		}
		// The response body is a pipe: the handler returns at once
		// with the read end set as the body stream (size -1: read to
		// EOF), and hertz forwards what it reads as it reads it. The
		// write end is fed from a goroutine, one event per write, so
		// the client sees each event as it is produced.
		pr, pw := io.Pipe()
		c.Response.Header.SetContentType("text/event-stream; charset=utf-8")
		c.Response.Header.Set("Cache-Control", "no-cache")
		// When the client goes away hertz closes the body stream; the
		// wrapper closes the write end with it, so the goroutine's
		// next write fails instead of blocking forever.
		c.SetBodyStream(&bodyStream{Reader: pr, writer: pw}, -1)
		go writeTicks(pw, count)
	})
	return s, nil
}
