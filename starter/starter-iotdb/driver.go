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

// driver.go is the construction seam: the Driver interface and the bundled
// DefaultDriver, which turns a bound Config into the model-specific session
// pool and wraps it in a Client.

package StarterIoTDB

import (
	"context"
	"strconv"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/governance"
	"go-spring.org/stdlib/errutil"
)

// Driver defines how to create an IoTDB client. It is a container bean: the
// starter registers the bundled [DefaultDriver] unconditionally, and an
// application may contribute its own Driver bean. The entry's ${driver} key
// selects which Driver builds that instance.
//
// CreateClient returns the module's exported [Client] — the wrapper
// applications inject — complete with its identity and governance. The name is
// the config entry's key (spring.iotdb.<name>); Config stays a pure projection
// of the entry's properties, so the instance name is passed separately.
type Driver interface {
	CreateClient(ctx context.Context, name string, c Config, runtime *governance.Runtime) (*Client, error)
}

// DefaultDriver is the default implementation of [Driver].
type DefaultDriver struct{}

// CreateClient builds the session pool selected by c.Model and returns a
// Client over it. It validates the config and does not open a connection; the
// pool connects when a session is first acquired. The startup probe, when
// configured with c.Ping, is the starter constructor's concern.
func (DefaultDriver) CreateClient(_ context.Context, _ string, c Config, runtime *governance.Runtime) (*Client, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	poolConf, err := poolConfig(c)
	if err != nil {
		return nil, err
	}
	connectionTimeout := durationToMillis(c.Pool.ConnectionTimeout)
	waitTimeout := durationToMillis(c.Pool.WaitTimeout)
	switch c.Model {
	case ModelTable:
		pool := client.NewTableSessionPool(poolConf, c.Pool.MaxSize, connectionTimeout, waitTimeout, c.Pool.Compression)
		return NewTableClient(&pool, c, runtime)
	case ModelTree:
		pool := client.NewSessionPool(poolConf, c.Pool.MaxSize, connectionTimeout, waitTimeout, c.Pool.Compression)
		return NewTreeClient(&pool, c, runtime)
	default:
		return nil, errutil.Explain(nil, "iotdb: unsupported model %q", c.Model)
	}
}

// poolConfig projects Config onto the client library's pool configuration. The
// library fixes the SQL dialect when the pool is constructed, so the dialect is
// selected by the pool constructor, not here.
func poolConfig(c Config) (*client.PoolConfig, error) {
	tlsConfig, err := c.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "iotdb: build tls config")
	}
	pc := &client.PoolConfig{
		UserName:        c.Username,
		Password:        c.Password,
		FetchSize:       int32(c.FetchSize),
		TimeZone:        c.TimeZone,
		ConnectRetryMax: c.ConnectRetryMax,
		Database:        c.Database,
	}
	if len(c.NodeUrls) > 0 {
		pc.NodeUrls = append([]string(nil), c.NodeUrls...)
	} else {
		pc.Host = c.Host
		pc.Port = strconv.Itoa(c.Port)
	}
	if tlsConfig != nil {
		pc.TLSConfig = &client.TLSConfig{Config: tlsConfig}
	}
	return pc, nil
}

// durationToMillis converts a positive duration to the millisecond value the
// client library takes, keeping at least one millisecond.
func durationToMillis(d time.Duration) int {
	ms := int(d / time.Millisecond)
	if ms < 1 {
		return 1
	}
	return ms
}
