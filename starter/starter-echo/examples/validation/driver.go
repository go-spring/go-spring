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

	"github.com/go-playground/validator/v10"
	StarterEcho "go-spring.org/starter-echo"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterEcho.Config) (*StarterEcho.Server, error) {
	s, err := StarterEcho.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	e := s.Echo()

	// Echo ships no validator: c.Validate answers
	// ErrValidatorNotRegistered until the application installs one on
	// the engine. go-playground/validator is the usual choice, and it
	// is the application's dependency, not the starter's.
	e.Validator = &goPlaygroundValidator{v: validator.New()}

	// A failed bind or validation is returned as an echo.HTTPError so
	// the one error handler below owns the shape of every 400.
	e.HTTPErrorHandler = jsonErrorHandler

	e.POST("/orders", createOrder)
	e.GET("/greet", greet)
	return s, nil
}
