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

// Package main is starter-iotdb's driver example: a custom Driver bean
// selected by the entry's ${driver} key wraps the bundled DefaultDriver and
// builds the client without touching any other instance.
package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterIoTDB "go-spring.org/starter-iotdb"
	"go-spring.org/stdlib/errutil"
)

func init() {
	// A custom Driver bean, named so each entry can cite it in its ${driver}
	// key. It sits beside the bundled DefaultDriver rather than replacing it.
	gs.Provide(func() StarterIoTDB.Driver {
		return AnotherIoTDBDriver{}
	}).Name("another")
}

type AnotherIoTDBDriver struct {
	StarterIoTDB.DefaultDriver
}

func (d AnotherIoTDBDriver) CreateClient(ctx context.Context, name string, config StarterIoTDB.Config, runtime *outbound.Runtime) (*StarterIoTDB.Client, error) {
	log.Info(ctx, log.TagAppDef, "AnotherIoTDBDriver::CreateClient")
	return d.DefaultDriver.CreateClient(ctx, name, config, runtime)
}

const (
	database = "root.driver_example"
	device   = "root.driver_example.d1"
	column   = "temperature"
)

type Service struct {
	Iotdb *StarterIoTDB.Client `autowire:"graph"`
}

func main() {
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	c := ts.Service.Iotdb
	if err := StarterIoTDB.HealthCheck(ctx, c); err != nil {
		smoke.Fail("HealthCheck: %v", err)
	}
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
	tablet.SetValueAt(24.5, 0, 0)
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
	if err != nil || value != 24.5 {
		smoke.Fail("Query: value=%v err=%v", value, err)
	}
	fmt.Printf("Driver example OK: Tablet/Query via custom Driver (value=%.1f)\n", value)
}
