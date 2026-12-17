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
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-kratos/kratos/v2/errors"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct {
	biz *Service
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosHTTP.Config) (*StarterKratosHTTP.Server, error) {
	s, err := StarterKratosHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	r := s.HTTP().Route("/")
	r.POST("/greet", func(ctx khttp.Context) error {
		var req Request
		if err := json.NewDecoder(ctx.Request().Body).Decode(&req); err != nil {
			return errors.BadRequest("INVALID_JSON", "malformed request body").WithCause(err)
		}
		if err := req.validate(); err != nil {
			return err
		}
		// Past validation: this is the only counter increment.
		d.biz.handled.Add(1)
		return ctx.String(http.StatusOK, fmt.Sprintf("Hello, %s (age %d)", req.Name, req.Age))
	})
	r.GET("/stats", func(ctx khttp.Context) error {
		return ctx.String(http.StatusOK, fmt.Sprintf("handled=%d", d.biz.handled.Load()))
	})
	return s, nil
}
