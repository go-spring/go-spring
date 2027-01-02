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

// Package main is starter-iotdb's observability example: importing
// starter-actuator and starter-otel is the whole wiring. The example runs a
// minimal write/read against IoTDB, then asserts the actuator health probes
// and the OTel metrics and trace signals.
package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	StarterIoTDB "go-spring.org/starter-iotdb"
	_ "go-spring.org/starter-otel"
	"go-spring.org/stdlib/errutil"
)

const (
	database = "root.obs"
	device   = "root.obs.d1"
	column   = "temperature"
)

type Service struct {
	Iotdb *StarterIoTDB.Client `autowire:"a"`
}

func main() {
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	c := ts.Service.Iotdb
	if err := c.Exec(ctx, "CREATE DATABASE "+database); err != nil {
		smoke.Fail("CREATE DATABASE: %v", err)
	}
	if err := c.Exec(ctx, "CREATE TIMESERIES "+device+"."+column+" WITH DATATYPE=DOUBLE, ENCODING=PLAIN"); err != nil {
		smoke.Fail("CREATE TIMESERIES: %v", err)
	}

	tablet, err := client.NewTablet(device,
		[]*client.MeasurementSchema{{Measurement: column, DataType: client.DOUBLE}}, 1)
	if err != nil {
		smoke.Fail("NewTablet: %v", err)
	}
	tablet.SetTimestamp(1_700_000_000_000, 0)
	tablet.SetValueAt(23.5, 0, 0)
	tablet.RowSize = 1
	if err := c.Insert(ctx, tablet); err != nil {
		smoke.Fail("Insert: %v", err)
	}

	var value float64
	err = c.Query(ctx, "SELECT "+column+" FROM "+device, func(rows *StarterIoTDB.Rows) error {
		ok, err := rows.Next(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return errutil.Explain(nil, "query returned no rows")
		}
		name := column
		for _, n := range rows.GetColumnNames() {
			if n == column || strings.HasSuffix(n, "."+column) {
				name = n
				break
			}
		}
		value, err = rows.GetDouble(name)
		return err
	})
	if err != nil || value != 23.5 {
		smoke.Fail("Query: value=%v err=%v", value, err)
	}

	health()
	observability()
	fmt.Println("observability OK: iotdb metrics+traces")
}

func health() {
	const base = "http://127.0.0.1:9370"
	smoke.Get(base + "/health").AssertStatus(http.StatusOK)
	smoke.Get(base + "/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP (iotdb health.Indicator aggregated)")
}

func observability() {
	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "iotdb-example"); err != nil {
		smoke.Fail("%v", err)
	}
}
