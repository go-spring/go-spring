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
	"strings"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterIoTDB "go-spring.org/starter-iotdb"
	"go-spring.org/stdlib/errutil"
)

const (
	tableDatabase = "iotdb_smoke_table"
	tableName     = "readings"
	treeDatabase  = "root.iotdb_smoke"
	treeDevice    = "root.iotdb_smoke.d1"
	treeColumn    = "temperature"
)

type Service struct {
	Admin *StarterIoTDB.Client `autowire:"admin"`
	Table *StarterIoTDB.Client `autowire:"table"`
	Tree  *StarterIoTDB.Client `autowire:"tree"`
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

// runTest exercises the IoTDB round trip: create the table and tree schemas,
// write one tablet through each model, read both rows back and check health.
func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service

	if err := s.Admin.Exec(ctx, "CREATE DATABASE IF NOT EXISTS "+tableDatabase); err != nil {
		smoke.Fail("create table database: %v", err)
	}
	// The admin pool is configured with one session and no default database.
	// Refusing the two commented USE forms must not let either one reach the
	// pooled session; otherwise the database selected here would leak into the
	// unqualified CREATE TABLE below. That statement is valid when a database is
	// selected, so its failure proves the session stayed untouched.
	for _, sql := range []string{
		"/* comment */ USE " + tableDatabase,
		"-- comment\nUSE " + tableDatabase,
	} {
		err := s.Admin.Exec(ctx, sql)
		if err == nil || !strings.Contains(err.Error(), "USE is not supported") {
			smoke.Fail("reject commented USE: Exec(%q): %v", sql, err)
		}
	}
	if err := s.Admin.Exec(ctx, "CREATE TABLE IF NOT EXISTS leak_probe (device STRING TAG, temperature DOUBLE FIELD)"); err == nil {
		smoke.Fail("empty-database pool reuse: unqualified CREATE TABLE succeeded after a rejected USE")
	}
	if err := s.Table.Exec(ctx, "CREATE TABLE IF NOT EXISTS "+tableName+
		" (device STRING TAG, temperature DOUBLE FIELD)"); err != nil {
		smoke.Fail("create table: %v", err)
	}
	if err := s.Tree.Exec(ctx, "CREATE DATABASE "+treeDatabase); err != nil {
		smoke.Fail("create tree database: %v", err)
	}
	if err := s.Tree.Exec(ctx, "CREATE TIMESERIES "+treeDevice+"."+treeColumn+
		" WITH DATATYPE=DOUBLE, ENCODING=PLAIN"); err != nil {
		smoke.Fail("create timeseries: %v", err)
	}

	now := time.Now().UnixMilli()

	tablet, err := client.NewRelationalTablet(tableName, []*client.MeasurementSchema{
		{Measurement: "device", DataType: client.STRING},
		{Measurement: "temperature", DataType: client.DOUBLE},
	}, []client.ColumnCategory{client.TAG, client.FIELD}, 1)
	if err != nil {
		smoke.Fail("build table tablet: %v", err)
	}
	tablet.SetTimestamp(now, 0)
	tablet.SetValueAt("d1", 0, 0)
	tablet.SetValueAt(21.5, 1, 0)
	tablet.RowSize = 1
	if err := s.Table.Insert(ctx, tablet); err != nil {
		smoke.Fail("insert table tablet: %v", err)
	}

	tablet, err = client.NewTablet(treeDevice,
		[]*client.MeasurementSchema{{Measurement: treeColumn, DataType: client.DOUBLE}}, 1)
	if err != nil {
		smoke.Fail("build tree tablet: %v", err)
	}
	tablet.SetTimestamp(now, 0)
	tablet.SetValueAt(22.5, 0, 0)
	tablet.RowSize = 1
	if err := s.Tree.Insert(ctx, tablet); err != nil {
		smoke.Fail("insert tree tablet: %v", err)
	}

	if err := StarterIoTDB.HealthCheck(ctx, s.Table); err != nil {
		smoke.Fail("health check table: %v", err)
	}
	if err := StarterIoTDB.HealthCheck(ctx, s.Tree); err != nil {
		smoke.Fail("health check tree: %v", err)
	}

	tableValue, err := readDouble(ctx, s.Table,
		"SELECT temperature FROM "+tableName+" ORDER BY time DESC LIMIT 1", "temperature")
	if err != nil {
		smoke.Fail("query table: %v", err)
	}
	treeValue, err := readDouble(ctx, s.Tree,
		"SELECT "+treeColumn+" FROM "+treeDevice+" ORDER BY time DESC LIMIT 1", treeColumn)
	if err != nil {
		smoke.Fail("query tree: %v", err)
	}
	if tableValue != 21.5 {
		smoke.Fail("table value: got %v, want 21.5", tableValue)
	}
	if treeValue != 22.5 {
		smoke.Fail("tree value: got %v, want 22.5", treeValue)
	}
	fmt.Printf("IoTDB round trip OK: table=%.1f tree=%.1f\n", tableValue, treeValue)
}

func readDouble(ctx context.Context, c *StarterIoTDB.Client, sql, column string) (float64, error) {
	var (
		value float64
		found bool
	)
	if err := c.Query(ctx, sql, func(rows *StarterIoTDB.Rows) error {
		ok, err := rows.Next(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return errutil.Explain(nil, "query returned no rows")
		}
		name := resultColumn(rows, column)
		value, err = rows.GetDouble(name)
		if err != nil {
			return errutil.Explain(err, "columns: %v", rows.GetColumnNames())
		}
		found = true
		return nil
	}); err != nil {
		return 0, err
	}
	if !found {
		return 0, errutil.Explain(nil, "query returned no rows")
	}
	return value, nil
}

// resultColumn finds the queried measurement in a result set. The table model
// names it after the column; the tree model names it after the full timeseries
// path, so the measurement suffix is accepted too.
func resultColumn(rows *StarterIoTDB.Rows, column string) string {
	for _, name := range rows.GetColumnNames() {
		if name == column || strings.HasSuffix(name, "."+column) {
			return name
		}
	}
	return column
}
