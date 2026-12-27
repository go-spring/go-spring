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
	"fmt"
	"time"

	"github.com/milvus-io/milvus-sdk-go/v2/entity"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterMilvus "go-spring.org/starter-milvus"
)

const coll = "go_spring_example"

type Service struct {
	Client *StarterMilvus.Client `autowire:"a"`
}

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service
	// Milvus takes about a second to accept connections; smoke.Run waited half.
	time.Sleep(500 * time.Millisecond)

	// Create a collection with a float vector field (dim 8).
	if err := s.Client.NewCollection(ctx, coll, 8); err != nil {
		smoke.Fail("CREATE failed: %v", err)
	}

	// Insert one row with an ID and vector.
	idCol := entity.NewColumnInt64("id", []int64{1})
	vecCol := entity.NewColumnFloatVector("vector", 8, [][]float32{
		{0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8},
	})
	if _, err := s.Client.Insert(ctx, coll, "", idCol, vecCol); err != nil {
		smoke.Fail("INSERT failed: %v", err)
	}
	_ = s.Client.Flush(ctx, coll, false)

	if err := s.Client.LoadCollection(ctx, coll, false); err != nil {
		smoke.Fail("LOAD failed: %v", err)
	}

	vec2search := []entity.Vector{entity.FloatVector{0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8}}
	sp, err := entity.NewIndexFlatSearchParam()
	if err != nil {
		smoke.Fail("SEARCH param failed: %v", err)
	}
	results, err := s.Client.Search(ctx, coll, nil, "", []string{"id"}, vec2search, "vector", entity.L2, 1, sp)
	if err != nil {
		smoke.Fail("SEARCH failed: %v", err)
	}
	if len(results) == 0 {
		smoke.Fail("SEARCH returned no results")
	}

	fmt.Println("Milvus round trip OK: hit id=", results[0].IDs.FieldData().GetScalars().GetLongData().Data)
}
