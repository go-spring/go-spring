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

// Command provider is a conformance probe: it registers the configured instance
// and stays alive until it receives SIGTERM/SIGINT. An external script then
// queries the platform to observe the registration and its deregistration.
package main

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-discovery-nacos"
	"go-spring.org/stdlib/goutil"
)

type ready struct{}

func (r *ready) Run(ctx context.Context) error {
	goutil.Go(ctx, func(ctx context.Context) {
		time.Sleep(time.Second)
		fmt.Println("PROVIDER_READY")
	}, goutil.InheritCancel)
	return nil
}

func main() {
	gs.Provide(func() *ready { return &ready{} }).As[gs.Runner]()
	gs.Run()
}
