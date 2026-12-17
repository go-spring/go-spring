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
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	StarterHertz "go-spring.org/starter-hertz"
)

// appDriver is the one Driver both instances are built through: the standard
// assembly from the bundled DefaultDriver, then the application's routes and
// middleware — the same on every server, because the instance name is opaque
// to a driver.
type appDriver struct{}

func (appDriver) CreateServer(ctx context.Context, name string, c StarterHertz.Config) (*StarterHertz.Server, error) {
	s, err := StarterHertz.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	h := s.Hertz()
	h.Use(func(ctx context.Context, c *app.RequestContext) {
		c.Header("X-App", "go-spring")
		c.Next(ctx)
	})
	h.GET("/echo/:name", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "Hello, " + c.Param("name")})
	})
	h.GET("/greet", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "Hi, " + c.Query("name")})
	})
	return s, nil
}
