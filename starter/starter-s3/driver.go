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

// driver.go is the "construction seam" concept of this starter: the Driver
// interface + the bundled DefaultDriver, which owns full client assembly
// (credentials, region, bucket-lookup style, the connection pool built from
// the shared pool block, and the DynamicTransport the wrapper's
// declaration+resilience stack is installed into).

package StarterS3

import (
	"context"
	"net/http"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to create an S3 client — THE extension point for
// customizing client assembly. It is a CONTAINER BEAN: the starter registers the
// bundled [DefaultDriver] unconditionally, and a company or umbrella starter may
// contribute its own Driver bean — the entry's ${driver} key decides which one a
// client is built through. Because a custom driver is a bean, it may inject the
// configuration/beans it needs — e.g. company config bound from a properties
// file at wiring time. Two customization shapes: ADD to the default by calling
// [DefaultDriver.CreateClient] (or embedding DefaultDriver) and customizing the
// returned Client; REPLACE by building the raw minio client your own way — over
// a [NewDynamicTransport], the one seat through which [NewClient] can govern it
// — and handing both to [NewClient].
//
// CreateClient returns the module's exported [Client] — the wrapper apps inject
// — not the raw *minio.Client, so a driver takes part in the type the rest of
// the ecosystem sees. It returns the client COMPLETE: config fixes the endpoint the
// resilience service label is derived from, the driver hands the wrapper the
// [DynamicTransport] it installed so the guarded transport can be swapped in,
// and runtime supplies the container's facilities (see [outbound.Runtime]),
// which [NewClient] applies while building. Nothing patches the client
// afterwards.
//
// runtime is one object rather than a parameter per capability so this interface
// — which every company driver implements — stays stable as capabilities are
// added. A driver that has no use for one of its authorities simply ignores it.
//
// Every client under ${spring.s3} is built through the Driver bean its ${driver}
// key selects, and per-instance differences are expressed through [Config].
//
// name is the config entry's key (spring.s3.<name>), passed as an argument rather
// than carried on Config — Config stays a pure projection of the entry's
// properties, and the instance name is the map key, not a value in it. Every
// Driver constructor in this project takes it whether or not a given
// implementation uses it, so a custom driver always has the instance's
// identity at hand. name is OPAQUE to the driver: use it for logs, errors and
// labels, and pass it down to what it builds — but never branch on it.
// Per-instance differences belong in [Config]; picking another implementation
// belongs to the entry's ${driver} key.
type Driver interface {
	CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Client, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct{}

// CreateClient creates a new S3 client from the provided configuration.
//
// The transport is fixed inside minio.Options at construction and cannot be
// swapped on the client afterwards, while the declaration+resilience transport
// is built by the wrapper's constructor ([NewClient]). So CreateClient installs
// a thin [DynamicTransport] (an atomic RoundTripper indirection) as the client's
// transport and returns a wrapper built over it: [NewClient] swaps the
// declaration+resilience stack in, with the indirection keeping it installable
// after minio.New has already captured the transport.
func (DefaultDriver) CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Client, error) {
	pool := NewTransport(config.Pool)
	tlsCfg, err := config.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "s3: tls")
	}
	if tlsCfg != nil {
		pool.TLSClientConfig = tlsCfg
	}
	dyn := NewDynamicTransport(pool)
	cl, err := newMinioClient(config, dyn)
	if err != nil {
		return nil, errutil.Explain(err, "s3: create client failed for %s", config.Endpoint)
	}
	return NewClient(cl, dyn, config, runtime)
}

// newMinioClient builds a minio client over transport. The driver calls it
// with the swappable [DynamicTransport]; [NewClient] calls it with the pool
// under that indirection to retain a raw probe client sharing the same
// connection pool.
func newMinioClient(config Config, transport http.RoundTripper) (*minio.Client, error) {
	return minio.New(config.Endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(config.AccessKeyID, config.SecretAccessKey, config.SessionToken),
		Secure:       config.UseSSL,
		Region:       config.Region,
		BucketLookup: bucketLookup(config.BucketLookup),
		Transport:    transport,
	})
}

// bucketLookup maps the config string onto minio's BucketLookupType. The
// value is already validated by the Config's expr, so every case returns.
// "virtual-host" is an alias of the DNS lookup (bucket in the host name);
// minio v7.0.74 spells that mode BucketLookupDNS.
func bucketLookup(s string) minio.BucketLookupType {
	switch s {
	case "virtual-host", "dns":
		return minio.BucketLookupDNS
	case "path":
		return minio.BucketLookupPath
	default:
		return minio.BucketLookupAuto
	}
}
