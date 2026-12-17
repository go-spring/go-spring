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
	"github.com/cloudwego/hertz/pkg/common/utils"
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
	h := s.Hertz()
	h.POST("/orders", func(_ context.Context, c *app.RequestContext) {
		var req orderRequest
		// Bind decodes the body into req; Validate then runs the vd
		// tags. Two calls, because the error of each means a
		// different thing to the caller.
		if err := binder.Bind(&c.Request, &req, c.Params); err != nil {
			invalidRequest(c, err)
			return
		}
		if err := binder.Validate(&c.Request, &req); err != nil {
			validationFailed(c, &req, err)
			return
		}
		c.JSON(http.StatusOK, utils.H{"order_id": "ord-" + req.Item, "item": req.Item, "count": req.Count})
	})
	h.GET("/greet", func(_ context.Context, c *app.RequestContext) {
		var req greetRequest
		if err := binder.Bind(&c.Request, &req, c.Params); err != nil {
			invalidRequest(c, err)
			return
		}
		if err := binder.Validate(&c.Request, &req); err != nil {
			validationFailed(c, &req, err)
			return
		}
		c.JSON(http.StatusOK, utils.H{"message": "Hi, " + req.Name})
	})
	return s, nil
}
