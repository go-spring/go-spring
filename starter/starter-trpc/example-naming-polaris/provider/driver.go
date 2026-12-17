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
	"os"

	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/example-naming-polaris/idl"
	_ "trpc.group/trpc-go/trpc-naming-polarismesh"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds (the server the trpc_go.yaml describes), then this
// example's services registered on it. It is a bean, so a real application's
// driver would inject whatever its services need here.
type apiDriver struct {
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterTRPC.Config) (*StarterTRPC.Server, error) {
	s, err := StarterTRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	greetpb.RegisterGreeterService(s, &greeter{instance: os.Getenv("PROVIDER_INSTANCE")})
	return s, nil
}
