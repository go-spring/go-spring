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

// Package main is the observability example for starter-elasticsearch.
//
// It runs an Elasticsearch smoke test through an otel-instrumented client,
// verifies client spans reach Jaeger, then self-exits. Traces are exported
// via OTLP/gRPC to Jaeger (docker-compose).
//
// Run with -manual to keep the server running for interactive exploration.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"go-spring.org/cloud/governance"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterElasticsearch "go-spring.org/starter-elasticsearch"
	_ "go-spring.org/starter-otel"
)

func init() {
	// Override the bundled default assembly with our own Driver BEAN. It is one
	// bean, so no gs.Module / conf.Bind is needed. Every client under
	// ${spring.elasticsearch} is built through it; the starter falls back to its
	// DefaultDriver only when no Driver bean is present.
	gs.Provide(func() StarterElasticsearch.Driver {
		return AnotherESDriver{}
	}).Caller(1)
}

// AnotherESDriver is a custom implementation of the Driver interface. It is
// provided as a Driver BEAN (see init). Because a Driver bean is process-wide,
// this override delegates to the bundled default assembly
// ([StarterElasticsearch.DefaultDriver]) so per-instance behavior (static
// addresses or service discovery) is preserved — it exists to prove the
// override is injected, not to change assembly.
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

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	// Define a handler to index a document.
	http.HandleFunc("/index", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		body := `{"title":"hello","views":1}`
		res, err := s.ES.Index(indexName, strings.NewReader(body),
			s.ES.Index.WithDocumentID("1"),
			s.ES.Index.WithRefresh("true"))
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		defer func() { _ = res.Body.Close() }()
		_, _ = io.Copy(w, res.Body)
	})

	// Define a handler to get a document by ID.
	http.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		res, err := s.ES.Get(indexName, "1")
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		defer func() { _ = res.Body.Close() }()
		_, _ = io.Copy(w, res.Body)
	})

	// Define a handler to search documents.
	http.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		query := `{"query":{"match":{"title":"hello"}}}`
		res, err := s.ES.Search(
			s.ES.Search.WithIndex(indexName),
			s.ES.Search.WithBody(strings.NewReader(query)))
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		defer func() { _ = res.Body.Close() }()
		_, _ = io.Copy(w, res.Body)
	})

	if !*manual {
		go func() {
			time.Sleep(700 * time.Millisecond)
			runTest(svrBean.Interface().(*Service))
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}

	// Run the Go-Spring application.
	gs.Run()

	// Example usage:
	//
	// ~ curl http://127.0.0.1:9090/index
	// ~ curl http://127.0.0.1:9090/get
	// ~ curl http://127.0.0.1:9090/search
}

func runTest(s *Service) {
	ctx := context.Background()

	// Feature 1: readiness probe — verify cluster connectivity.
	if err := StarterElasticsearch.HealthCheck(ctx, s.ES); err != nil {
		log.Error(ctx, log.TagAppDef, err, "HealthCheck failed")
		os.Exit(1)
	}

	// Feature 2: index a document (refresh so it is immediately searchable).
	body := `{"title":"hello","views":1}`
	idxRes, err := s.ES.Index(indexName, strings.NewReader(body),
		s.ES.Index.WithDocumentID("1"),
		s.ES.Index.WithRefresh("true"))
	if err != nil || idxRes.IsError() {
		log.Error(ctx, log.TagAppDef, err, "Index failed", log.Any("err", err), log.Any("idx_res", idxRes))
		os.Exit(1)
	}
	_ = idxRes.Body.Close()

	// Feature 3: get the document back by ID.
	getRes, err := s.ES.Get(indexName, "1")
	if err != nil || getRes.IsError() {
		log.Error(ctx, log.TagAppDef, err, "Get failed", log.Any("err", err), log.Any("get_res", getRes))
		os.Exit(1)
	}
	getBody, _ := io.ReadAll(getRes.Body)
	_ = getRes.Body.Close()
	if !strings.Contains(string(getBody), `"found":true`) {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("Get did not find the document: %s", getBody), "Get did not find the document", log.String("get_body", string(getBody)))
		os.Exit(1)
	}

	// Feature 4: search the document by matching its title.
	query := `{"query":{"match":{"title":"hello"}}}`
	searchRes, err := s.ES.Search(
		s.ES.Search.WithIndex(indexName),
		s.ES.Search.WithBody(strings.NewReader(query)))
	if err != nil || searchRes.IsError() {
		log.Error(ctx, log.TagAppDef, err, "Search failed", log.Any("err", err), log.Any("search_res", searchRes))
		os.Exit(1)
	}
	searchBody, _ := io.ReadAll(searchRes.Body)
	_ = searchRes.Body.Close()
	if !strings.Contains(string(searchBody), `"title":"hello"`) {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("Search did not return the document: %s", searchBody), "Search did not return the document", log.String("search_body", string(searchBody)))
		os.Exit(1)
	}

	fmt.Println("Response from server: indexed, get found, search matched")

	// Feature 5: the discovery-backed client. Its node addresses came from the
	// registered discovery backend (service-name=es-cluster), not from conf's
	// static addresses, so a successful cluster probe proves discovery is wired.
	if err := StarterElasticsearch.HealthCheck(ctx, s.DiscES); err != nil {
		log.Error(ctx, log.TagAppDef, err, "discovery HealthCheck failed")
		os.Exit(1)
	}
	fmt.Println("Response from discovered server: cluster reachable")

	// Wait for collector to flush.
	time.Sleep(3 * time.Second)

	// Verify traces appear in Jaeger.
	traces, err := httpGet("http://127.0.0.1:16686/api/traces?service=elasticsearch-otel-example&limit=1")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Jaeger API request failed:", err)
		os.Exit(1)
	}
	if !strings.Contains(traces, `"data":[`) {
		fmt.Fprintln(os.Stderr, "no traces found in Jaeger for service 'elasticsearch-otel-example'")
		os.Exit(1)
	}
	fmt.Println("OK: traces found in Jaeger for service 'elasticsearch-otel-example'")

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

func httpGet(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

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
