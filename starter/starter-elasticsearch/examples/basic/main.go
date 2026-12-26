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

// Package main is starter-elasticsearch's basic example: HealthCheck plus
// Index/Get/Search against Elasticsearch. Discovery, driver, governance and
// observability each live in their own sibling example.
package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterElasticsearch "go-spring.org/starter-elasticsearch"
)

const indexName = "starter-es-example"

type Service struct {
	ES *StarterElasticsearch.Client `autowire:"docs"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the Index/Get/Search smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	esCRUD(ctx, ts.Service.ES)
}

func esCRUD(ctx context.Context, es *StarterElasticsearch.Client) {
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

	query := `{"query":{"match":{"title":"hello"}}}`
	searchRes, err := es.Search(
		es.Search.WithIndex(indexName),
		es.Search.WithBody(strings.NewReader(query)))
	if err != nil || searchRes.IsError() {
		smoke.Fail("Search: err=%v res=%v", err, searchRes)
	}
	searchBody, _ := io.ReadAll(searchRes.Body)
	_ = searchRes.Body.Close()
	if !strings.Contains(string(searchBody), `"title":"hello"`) {
		smoke.Fail("Search did not match document: %s", searchBody)
	}
	fmt.Println("elasticsearch: Index/Get/Search OK")
}
