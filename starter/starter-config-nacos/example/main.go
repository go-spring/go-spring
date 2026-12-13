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

// This example demonstrates the Nacos remote configuration provider and the
// version -> bean hot-reload link:
//
//  1. app.properties imports config from Nacos via
//     spring.config.import=optional:nacos:.../gs-config-demo?...
//  2. A bean binds demo.message to a gs.Dync[string] field.
//  3. The example publishes a new value to Nacos; the provider's change
//     listener triggers a property refresh, and the bound field updates
//     without a restart.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-config-nacos"
	StarterNacos "go-spring.org/starter-nacos"
	"go-spring.org/stdlib/errutil"
	// Blank-import registers the "nacos" config provider, consumable via
	// spring.config.import with live hot-reload.
)

const (
	dataID    = "gs-config-demo"
	group     = "DEFAULT_GROUP"
	nacosAddr = "127.0.0.1:8848"
)

// Demo binds a dynamic configuration field sourced from the imported Nacos
// data id. It is registered as a root object so the container creates it
// eagerly.
type Demo struct {
	Message gs.Dync[string] `value:"${demo.message:=none}"`
}

func main() {
	// Publish through the SDK's gRPC path so the example works on Nacos 2.x
	// and 3.x alike; 3.2+ removed the v1 HTTP config API.
	cli, err := StarterNacos.NewConfigClient(StarterNacos.Settings{
		Servers: []string{nacosAddr},
		Timeout: 5 * time.Second,
	})
	if err != nil {
		log.Error(context.Background(), log.TagAppDef, err, "create nacos config client failed")
		os.Exit(1)
	}
	defer func() { _ = cli.Close() }()

	demoBean := gs.Provide(&Demo{}).As[gs.Rooter]()
	demo := demoBean.Interface().(*Demo)
	// Print on every change so a manual run (-manual) can watch the hot-reload
	// happen; the self-test reads the field directly.
	demo.Message.OnChanged(func(newVal, oldVal string) {
		if newVal != oldVal {
			fmt.Printf("demo.message: %q -> %q\n", oldVal, newVal)
		}
	})

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(demo, cli)
	}, "Follow the README commands in another terminal.")
}

func runTest(d *Demo, cli *StarterNacos.ConfigClient) {
	ctx := context.Background()

	// Publish a new value for the imported data id through the SDK (gRPC).
	want := "hello-" + time.Now().Format("150405")
	if err := publish(cli, want); err != nil {
		log.Error(ctx, log.TagAppDef, err, "publish config failed")
		os.Exit(1)
	}

	// The provider's change listener triggers a property refresh, which
	// re-fetches the config and updates the bound gs.Dync field. Poll until
	// the new value is visible or time out.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if got := d.Message.Value(); got == want {
			fmt.Println("hot-reload observed:", got)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	err := errutil.Explain(nil, "message=%q want=%q", d.Message.Value(), want)
	log.Error(ctx, log.TagAppDef, err, "hot-reload timeout")
	os.Exit(1)
}

// publish writes demo.message=<value> to the Nacos data id through the SDK's
// gRPC publish path (POST /nacos/v1/cs/configs is gone in Nacos 3.2+).
func publish(cli *StarterNacos.ConfigClient, value string) error {
	ok, err := cli.PublishConfig(context.Background(), vo.ConfigParam{
		DataId:  dataID,
		Group:   group,
		Content: "demo.message=" + value,
	})
	if err != nil {
		return err
	}
	if !ok {
		return errutil.Explain(nil, "nacos publish returned false")
	}
	return nil
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
