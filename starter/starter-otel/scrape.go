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

package StarterOTel

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// scrapeServer is the dedicated Prometheus scrape listener under
// spring.observability.metrics.port. It is a gs.Server, so its listener follows
// the normal server lifecycle: bound in Run (a port conflict fails startup),
// served for the life of the process, drained in Stop. port=0 leaves it
// unregistered and serves the handler through the actuator only.
type scrapeServer struct {
	addr string
	path string
	svr  *http.Server
}

var _ gs.Server = (*scrapeServer)(nil)

func newScrapeServer(port int, path string, handler http.Handler) *scrapeServer {
	addr := fmt.Sprintf(":%d", port)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	return &scrapeServer{
		addr: addr,
		path: path,
		svr:  &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second},
	}
}

// Run binds the listener immediately so a bind failure surfaces at startup,
// then serves the scrape handler until Stop shuts the server down. It is
// operator-facing, so it serves during startup and does not hold readiness on
// its own channel.
func (s *scrapeServer) Run(ctx context.Context, sig gs.ReadySignal) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return errutil.Explain(err, "observability: listen for prometheus scrape on %s", s.addr)
	}
	log.Info(ctx, log.TagAppDef, "prometheus scrape server listening",
		log.String("addr", ln.Addr().String()), log.String("path", s.path))
	_ = sig.TriggerAndWait()
	if err := s.svr.Serve(ln); err != nil && !errutil.IsServerClosed(err) {
		return errutil.Explain(err, "observability: serve prometheus scrape on %s", s.addr)
	}
	return nil
}

// Stop gracefully shuts the server down; the context bounds the drain. It is
// safe before Run ever bound a listener: Shutdown marks the server as closing,
// and a later Serve returns ErrServerClosed immediately.
func (s *scrapeServer) Stop(ctx context.Context) error {
	return s.svr.Shutdown(ctx)
}
