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

	StarterThrift "go-spring.org/starter-thrift"
	"go-spring.org/starter-thrift/example/idl/proto"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds (address, protocol, transport from Config), then this
// example's processor bound on it.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterThrift.Config) (*StarterThrift.Server, error) {
	s, err := StarterThrift.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// The application's logging decorator around the generated processor.
	s.SetProcessor(newLoggingProcessor(proto.NewEchoServiceProcessor(&Controller{})))
	return s, nil
}
