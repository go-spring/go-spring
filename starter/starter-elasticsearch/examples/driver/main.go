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

// Package main is starter-elasticsearch's driver example: a custom Driver bean
// selected by the entry's ${driver} key wraps the bundled DefaultDriver and
// builds the client without touching any other instance.
package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterElasticsearch "go-spring.org/starter-elasticsearch"
)

func init() {
	// A custom Driver bean, named so each entry can cite it in its ${driver}
	// key. It sits beside the bundled DefaultDriver rather than replacing it.
	gs.Provide(func() StarterElasticsearch.Driver {
		return AnotherESDriver{}
	}).Name("another")
}

type AnotherESDriver struct {
	StarterElasticsearch.DefaultDriver
}

func (d AnotherESDriver) CreateClient(ctx context.Context, name string, config StarterElasticsearch.Config, runtime *outbound.Runtime) (*StarterElasticsearch.Client, error) {
	log.Info(ctx, log.TagAppDef, "AnotherESDriver::CreateClient")
	return d.DefaultDriver.CreateClient(ctx, name, config, runtime)
}

const indexName = "starter-es-example"

type Service struct {
	ES *StarterElasticsearch.Client `autowire:"docs"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the driver smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	es := ts.Service.ES
	if err := StarterElasticsearch.HealthCheck(ctx, es); err != nil {
		smoke.Fail("HealthCheck: %v", err)
	}

	body := `{"title":"hello","views":1}`
	idxRes, err := es.Index(indexName, strings.NewReader(body),
		es.Index.WithDocumentID("1"),
		es.Index.WithRefresh("true"))
	if err != nil || idxRes.IsError() {
		smoke.Fail("Index: err=%v res=%v", err, idxRes)
	}
	_ = idxRes.Body.Close()

	getRes, err := es.Get(indexName, "1")
	if err != nil || getRes.IsError() {
		smoke.Fail("Get: err=%v res=%v", err, getRes)
	}
	getBody, _ := io.ReadAll(getRes.Body)
	_ = getRes.Body.Close()
	if !strings.Contains(string(getBody), `"found":true`) {
		smoke.Fail("Get did not find document: %s", getBody)
	}
	fmt.Println("Driver example OK: Index/Get/Search via custom Driver")
}
