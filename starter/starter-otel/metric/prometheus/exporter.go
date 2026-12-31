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

// Package prometheus registers the pull-based Prometheus metric exporter with
// the metric meter-exporter registry. It is registered by the top-level
// starter-otel package from its starter.go. Unlike the push-based otlp/stdout
// exporters, this one produces a scrape handler: the handler is contributed to
// the actuator as an endpoint.Endpoint, and when metrics.port>0 the starter
// registers a dedicated scrape server bean (a gs.Server) that serves the same
// handler on its own listener.
package prometheus

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go-spring.org/starter-otel/metric"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
)

// Register makes this exporter available under the name "prometheus". It is
// called from the starter's starter.go, so the package declares no init of its
// own: every registration the starter performs is readable in one place.
func Register() {
	metric.RegisterMeterExporter("prometheus", newPrometheus)
}

// newPrometheus builds a pull-based Prometheus reader plus the scrape handler.
// The otelprom exporter is itself a Reader; the handler renders the dedicated
// registry. The starter serves that handler through the actuator and, when
// metrics.port>0, through a dedicated scrape server bean.
func newPrometheus(_ context.Context, _ metric.MetricsConfig) (sdkmetric.Reader, *metric.PromServe, error) {
	reg := prometheus.NewRegistry()
	exp, err := otelprom.New(otelprom.WithRegisterer(reg))
	if err != nil {
		return nil, nil, err
	}
	return exp, &metric.PromServe{Handler: promhttp.HandlerFor(reg, promhttp.HandlerOpts{})}, nil
}
