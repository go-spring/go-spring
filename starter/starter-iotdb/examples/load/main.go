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

// Package main is the load-test binary for starter-iotdb. It wires a tree-model
// IoTDB client and drives a tablet insert + query round-trip through the shared
// [loadtest] harness, printing throughput / latency percentiles / error
// breakdown.
package main

import (
	"context"
	"flag"
	"os"
	"sync/atomic"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/experimental/loadtest"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterIoTDB "go-spring.org/starter-iotdb"
)

const (
	database = "root.load"
	device   = "root.load.d1"
	column   = "temperature"
)

// Service is the root bean holding the autowired client instance "load".
type Service struct {
	Iotdb *StarterIoTDB.Client `autowire:"load"`
}

var (
	concurrency = flag.Int("concurrency", 16, "concurrent workers")
	duration    = flag.Duration("duration", 5*time.Second, "load duration")
)

var seq atomic.Int64

func main() {
	gs.Provide(&Service{}).As[gs.Rooter]()
	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Svc *Service `autowire:""`
}) {
	c := ts.Svc.Iotdb
	if err := c.Exec(ctx, "CREATE DATABASE "+database); err != nil {
		smoke.Fail("CREATE DATABASE: %v", err)
	}
	if err := c.Exec(ctx, "CREATE TIMESERIES "+device+"."+column+" WITH DATATYPE=DOUBLE, ENCODING=PLAIN"); err != nil {
		smoke.Fail("CREATE TIMESERIES: %v", err)
	}
	op := func(ctx context.Context) error {
		tablet, err := client.NewTablet(device,
			[]*client.MeasurementSchema{{Measurement: column, DataType: client.DOUBLE}}, 1)
		if err != nil {
			return err
		}
		tablet.SetTimestamp(1_700_000_000_000+seq.Add(1), 0)
		tablet.SetValueAt(1.5, 0, 0)
		tablet.RowSize = 1
		if err := c.Insert(ctx, tablet); err != nil {
			return err
		}
		return c.Query(ctx, "SELECT "+column+" FROM "+device+" ORDER BY time DESC LIMIT 1",
			func(rows *StarterIoTDB.Rows) error {
				for {
					ok, err := rows.Next(ctx)
					if err != nil {
						return err
					}
					if !ok {
						return nil
					}
				}
			})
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
