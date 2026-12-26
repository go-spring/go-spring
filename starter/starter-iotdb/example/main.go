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
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/spring/gs"
	StarterIoTDB "go-spring.org/starter-iotdb"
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
	svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
}

func runTest(s *Service) {
	ctx := context.Background()

	if err := s.Admin.Exec(ctx, "CREATE DATABASE IF NOT EXISTS "+tableDatabase); err != nil {
		fail("create table database", err)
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
			fail("reject commented USE", fmt.Errorf("Exec(%q): %v", sql, err))
		}
	}
	if err := s.Admin.Exec(ctx, "CREATE TABLE IF NOT EXISTS leak_probe (device STRING TAG, temperature DOUBLE FIELD)"); err == nil {
		fail("empty-database pool reuse",
			fmt.Errorf("unqualified CREATE TABLE succeeded after a rejected USE"))
	}
	if err := s.Table.Exec(ctx, "CREATE TABLE IF NOT EXISTS "+tableName+
		" (device STRING TAG, temperature DOUBLE FIELD)"); err != nil {
		fail("create table", err)
	}
	if err := s.Tree.Exec(ctx, "CREATE DATABASE "+treeDatabase); err != nil {
		fail("create tree database", err)
	}
	if err := s.Tree.Exec(ctx, "CREATE TIMESERIES "+treeDevice+"."+treeColumn+
		" WITH DATATYPE=DOUBLE, ENCODING=PLAIN"); err != nil {
		fail("create timeseries", err)
	}

	now := time.Now().UnixMilli()

	tablet, err := client.NewRelationalTablet(tableName, []*client.MeasurementSchema{
		{Measurement: "device", DataType: client.STRING},
		{Measurement: "temperature", DataType: client.DOUBLE},
	}, []client.ColumnCategory{client.TAG, client.FIELD}, 1)
	if err != nil {
		fail("build table tablet", err)
	}
	tablet.SetTimestamp(now, 0)
	tablet.SetValueAt("d1", 0, 0)
	tablet.SetValueAt(21.5, 1, 0)
	tablet.RowSize = 1
	if err := s.Table.Insert(ctx, tablet); err != nil {
		fail("insert table tablet", err)
	}

	tablet, err = client.NewTablet(treeDevice,
		[]*client.MeasurementSchema{{Measurement: treeColumn, DataType: client.DOUBLE}}, 1)
	if err != nil {
		fail("build tree tablet", err)
	}
	tablet.SetTimestamp(now, 0)
	tablet.SetValueAt(22.5, 0, 0)
	tablet.RowSize = 1
	if err := s.Tree.Insert(ctx, tablet); err != nil {
		fail("insert tree tablet", err)
	}

	if err := StarterIoTDB.HealthCheck(ctx, s.Table); err != nil {
		fail("health check table", err)
	}
	if err := StarterIoTDB.HealthCheck(ctx, s.Tree); err != nil {
		fail("health check tree", err)
	}

	tableValue, err := readDouble(ctx, s.Table,
		"SELECT temperature FROM "+tableName+" ORDER BY time DESC LIMIT 1", "temperature")
	if err != nil {
		fail("query table", err)
	}
	treeValue, err := readDouble(ctx, s.Tree,
		"SELECT "+treeColumn+" FROM "+treeDevice+" ORDER BY time DESC LIMIT 1", treeColumn)
	if err != nil {
		fail("query tree", err)
	}
	if tableValue != 21.5 {
		fail("table value", fmt.Errorf("got %v, want 21.5", tableValue))
	}
	if treeValue != 22.5 {
		fail("tree value", fmt.Errorf("got %v, want 22.5", treeValue))
	}
	fmt.Printf("IoTDB round trip OK: table=%.1f tree=%.1f\n", tableValue, treeValue)
}

func readDouble(ctx context.Context, c *StarterIoTDB.Client, sql, column string) (float64, error) {
	var (
		value float64
		found bool
	)
	if err := c.Query(ctx, sql, func(dataSet *client.SessionDataSet) error {
		ok, err := dataSet.Next()
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("query returned no rows")
		}
		name := resultColumn(dataSet, column)
		value, err = dataSet.GetDouble(name)
		if err != nil {
			return fmt.Errorf("%w (columns: %v)", err, dataSet.GetColumnNames())
		}
		found = true
		return nil
	}); err != nil {
		return 0, err
	}
	if !found {
		return 0, fmt.Errorf("query returned no rows")
	}
	return value, nil
}

// resultColumn finds the queried measurement in a result set. The table model
// names it after the column; the tree model names it after the full timeseries
// path, so the measurement suffix is accepted too.
func resultColumn(dataSet *client.SessionDataSet, column string) string {
	for _, name := range dataSet.GetColumnNames() {
		if name == column || strings.HasSuffix(name, "."+column) {
			return name
		}
	}
	return column
}

func fail(what string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\n", what, err)
	os.Exit(1)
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
