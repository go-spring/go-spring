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

	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/examples/basic/idl/echo"
)

// Two Driver beans, each owning one instance's assembly. Both start from the
// bundled DefaultDriver's standard assembly; what they register differs, and
// that difference is why they are two beans rather than one driver branching
// on the instance name.

type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	s, err := StarterGoFrameGRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	echo.RegisterEchoServiceServer(s.GRPC(), &echoService{prefix: ""})
	return s, nil
}

type adminDriver struct{}

func (adminDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	s, err := StarterGoFrameGRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	echo.RegisterEchoServiceServer(s.GRPC(), &echoService{prefix: "admin:"})
	return s, nil
}
