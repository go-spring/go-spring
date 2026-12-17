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

	"github.com/go-kratos/kratos/v2/errors"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes on the native kratos HTTP
// server. It is a bean, so the Greeter the route calls is injected.
type apiDriver struct {
	g *Greeter
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosHTTP.Config) (*StarterKratosHTTP.Server, error) {
	s, err := StarterKratosHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.HTTP().Route("/").GET("/greet", func(ctx khttp.Context) error {
		who := ctx.Query().Get("name")
		if who == "" {
			return errors.BadRequest("INVALID_ARGUMENT", "name is required")
		}
		return ctx.String(http.StatusOK, d.g.greet(who))
	})
	return s, nil
}
