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

// Command example is starter-elasticsearch's example: Index/Get/Search +
// custom Driver bean, plus discovery, outbound rate-limit governance, actuator
// health probes, and OTel always on with "otel" profile export to Jaeger.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	StarterElasticsearch "go-spring.org/starter-elasticsearch"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
)

func init() {
	// Custom Driver bean overriding the bundled DefaultDriver.
	gs.Provide(func() StarterElasticsearch.Driver {
		return AnotherESDriver{}
	}).Caller(1)
}

type AnotherESDriver struct {
	StarterElasticsearch.DefaultDriver
}

func (d AnotherESDriver) CreateClient(ctx context.Context, c StarterElasticsearch.Config, runtime *governance.Runtime) (*StarterElasticsearch.Client, error) {
	log.Info(context.Background(), log.TagAppDef, "AnotherESDriver::CreateClient")
	return d.DefaultDriver.CreateClient(ctx, c, runtime)
}

const indexName = "starter-es-example"

type Service struct {
	ES     *StarterElasticsearch.Client `autowire:"docs"`
	DiscES *StarterElasticsearch.Client `autowire:"disc"`
}

func main() {
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(svrBean.Interface().(*Service))
	}, "curl http://127.0.0.1:9370/readyz")
}

func runTest(s *Service) {
	esCRUD(s.ES)
	discoveryAndGovernance(s.DiscES)
	health()
	observability()
}

func esCRUD(es *StarterElasticsearch.Client) {
	ctx := context.Background()
	if err := StarterElasticsearch.HealthCheck(ctx, es); err != nil {
		fail("HealthCheck: %v", err)
	}

	body := `{"title":"hello","views":1}`
	idxRes, err := es.Index(indexName, strings.NewReader(body),
		es.Index.WithDocumentID("1"),
		es.Index.WithRefresh("true"))
	if err != nil || idxRes.IsError() {
		fail("Index: err=%v res=%v", err, idxRes)
	}
	_ = idxRes.Body.Close()

	getRes, err := es.Get(indexName, "1")
	if err != nil || getRes.IsError() {
		fail("Get: err=%v res=%v", err, getRes)
	}
	getBody, _ := io.ReadAll(getRes.Body)
	_ = getRes.Body.Close()
	if !strings.Contains(string(getBody), `"found":true`) {
		fail("Get did not find document: %s", getBody)
	}

	query := `{"query":{"match":{"title":"hello"}}}`
	searchRes, err := es.Search(
		es.Search.WithIndex(indexName),
		es.Search.WithBody(strings.NewReader(query)))
	if err != nil || searchRes.IsError() {
		fail("Search: err=%v res=%v", err, searchRes)
	}
	searchBody, _ := io.ReadAll(searchRes.Body)
	_ = searchRes.Body.Close()
	if !strings.Contains(string(searchBody), `"title":"hello"`) {
		fail("Search did not match document: %s", searchBody)
	}
	fmt.Println("elasticsearch: Index/Get/Search OK (via custom Driver)")
}

func discoveryAndGovernance(es *StarterElasticsearch.Client) {
	ctx := context.Background()
	if err := StarterElasticsearch.HealthCheck(ctx, es); err != nil {
		fail("discovery HealthCheck: %v", err)
	}
	fmt.Println("discovery: elasticsearch resolved via backend -> cluster reachable")

	var admitted, rejected int
	for range 15 {
		res, err := es.Get(indexName, "1")
		switch {
		case err == nil:
			if res != nil && res.Body != nil {
				_, _ = io.Copy(io.Discard, res.Body)
				_ = res.Body.Close()
			}
			admitted++
		case errors.Is(err, chain.ErrRateLimited):
			rejected++
		default:
			fail("governance Get: %v", err)
		}
	}
	if admitted == 0 || rejected == 0 {
		fail("rate limit ineffective: admitted=%d rejected=%d", admitted, rejected)
	}
	fmt.Printf("governance: rate limit admitted=%d rejected=%d\n", admitted, rejected)
}

func health() {
	const base = "http://127.0.0.1:9370"
	mustStatus(base+"/health", http.StatusOK)
	mustStatus(base+"/readyz", http.StatusOK)
	fmt.Println("health: actuator probes UP (elasticsearch health.Indicator aggregated)")
}

func observability() {
	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "elasticsearch-example"); err != nil {
		fail("%v", err)
	}
}

func mustStatus(url string, want int) {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fail("unexpected status for %s: got %d want %d", url, resp.StatusCode, want)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
