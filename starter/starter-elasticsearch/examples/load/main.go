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

// Package main is the load-test binary for starter-elasticsearch. It wires an
// Elasticsearch client and drives an Index + Get round-trip through the shared
// [loadtest] harness, printing throughput / latency percentiles / error
// breakdown.
package main

import (
	"context"
	"flag"
	"os"
	"strings"
	"time"

	"go-spring.org/cloud/experimental/loadtest"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterElasticsearch "go-spring.org/starter-elasticsearch"
	"go-spring.org/stdlib/errutil"
)

const indexName = "starter-es-load"

// Service is the root bean holding the autowired client instance "load".
type Service struct {
	ES *StarterElasticsearch.Client `autowire:"load"`
}

var (
	concurrency = flag.Int("concurrency", 16, "concurrent workers")
	duration    = flag.Duration("duration", 5*time.Second, "load duration")
)

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()
	smoke.Run(runTest, "the load runs once on startup; -concurrency and -duration set its shape.")
}

func runTest(ctx context.Context, ts *struct {
	Svc *Service `autowire:""`
}) {
	s := ts.Svc
	doc := `{"v":"v"}`
	op := func(ctx context.Context) error {
		idxRes, err := s.ES.Index(indexName, strings.NewReader(doc),
			s.ES.Index.WithDocumentID("1"),
			s.ES.Index.WithRefresh("false"),
			s.ES.Index.WithContext(ctx))
		if err != nil {
			return err
		}
		if idxRes.IsError() {
			return errutil.Explain(nil, "elasticsearch: index "+idxRes.Status())
		}
		if err := idxRes.Body.Close(); err != nil {
			return err
		}
		getRes, err := s.ES.Get(indexName, "1", s.ES.Get.WithContext(ctx))
		if err != nil {
			return err
		}
		defer func() { _ = getRes.Body.Close() }()
		if getRes.IsError() {
			return errutil.Explain(nil, "elasticsearch: get %s", getRes.Status())
		}
		return nil
	}
	res := loadtest.New().
		Driver(loadtest.ClosedLoop{Concurrency: *concurrency}).
		Duration(*duration).
		Assert("zero-errors", loadtest.AssertErrorRateBelow(0.02)).
		Run(ctx, op)
	res.Print(os.Stdout)
	if !res.Passed() {
		smoke.Fail("load run failed its assertions")
	}
}
