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
// Elasticsearch client (resilience + fault hot-reloadable) and drives an
// Index + Get round-trip through the shared [loadtest] harness, printing
// throughput / latency percentiles / error breakdown. Toggle fault.* in
// conf/app.properties to "set fire" and watch the closed loop.
package main

import (
	"context"
	"flag"
	"os"
	"strings"
	"time"

	"go-spring.org/cloud/experimental/loadtest"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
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
	bean := gs.Provide(&Service{}).As[gs.Rooter]()
	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond) // let gs wire + the client reach the cluster
		runLoad(bean.Interface().(*Service))
	}, "the load runs once on startup; -concurrency and -duration set its shape.")
}

func runLoad(s *Service) {
	ctx := log.RootFields()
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
	loadtest.Run(ctx, loadtest.Config{Concurrency: *concurrency, Duration: *duration}, op).Print(os.Stdout)
}
