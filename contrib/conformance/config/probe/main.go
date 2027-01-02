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

// Command probe is the shared config boundary conformance probe. It imports
// every config starter and binds a typed dynamic value, printing VALUE=<int>
// every 500ms so check.sh can drive one backend at a time through its conf
// directory. The backend is selected by the spring.config.import line in
// conf/app.properties, not by the binary.
package main

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-config-apollo"
	_ "go-spring.org/starter-config-consul"
	_ "go-spring.org/starter-config-etcd"
	_ "go-spring.org/starter-config-file"
	_ "go-spring.org/starter-config-k8s"
	_ "go-spring.org/starter-config-nacos"
	_ "go-spring.org/starter-config-vault"
)

type probe struct {
	Message gs.Dync[int] `value:"${demo.message:=0}"`
}

func newProbe() *probe { return &probe{} }

func (p *probe) Run(ctx context.Context) error {
	tk := time.NewTicker(500 * time.Millisecond)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tk.C:
			fmt.Printf("VALUE=%d\n", p.Message.Value())
		}
	}
}

func main() {
	gs.Provide(newProbe).As[gs.Runner]()
	gs.Run()
}
