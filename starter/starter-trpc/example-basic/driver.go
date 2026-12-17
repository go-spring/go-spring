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
	"net/http"

	StarterTRPC "go-spring.org/starter-trpc"
	greet "go-spring.org/starter-trpc/example-basic/idl"
	_ "trpc.group/trpc-go/trpc-filter/recovery"
	trpc "trpc.group/trpc-go/trpc-go"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds (the server the trpc_go.yaml describes), then this
// example's services registered on it. It is a bean, so a real application's
// driver would inject whatever its services need here.
type apiDriver struct {
	hits *Counter
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterTRPC.Config) (*StarterTRPC.Server, error) {
	s, err := StarterTRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svc := &GreetServiceImpl{hits: d.hits}
	// One process, two services: each has its own entry in the file
	// and both are registered from this one function.
	greet.RegisterGreetServiceService(s, svc)
	greet.RegisterEchoServiceService(s, &EchoServiceImpl{})

	// A custom admin command, as trpc-go documents it, on the admin server
	// the file opened.
	a, err := trpc.GetAdminService(s.Server)
	if err != nil {
		return nil, err
	}

	a.HandleFunc("/cmds/greet/hits", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]int64{"hits": d.hits.Load()})
	})
	// What the asynchronous work has finished, readable the same way.
	a.HandleFunc("/cmds/greet/async", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]int64{"done": svc.asyncDone.Load()})
	})
	return s, nil
}
