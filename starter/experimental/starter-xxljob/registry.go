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

// registry.go is the registration/heartbeat half of the protocol: the
// executor periodically registers itself with the admin and removes itself on
// shutdown. It also owns the small helpers the executor uses (log files,
// outbound IP).

package StarterXXLJob

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go-spring.org/log"
)

// startRegistry starts the periodic registration/heartbeat loop. It reports
// false when Stop has already run, so a Run racing a shutdown does not start
// a loop that nobody will stop.
func (e *Executor) startRegistry(ctx context.Context) bool {
	stop := make(chan struct{})
	done := make(chan struct{})
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return false
	}
	e.regStop = stop
	e.regDone = done
	e.mu.Unlock()
	go func() {
		defer close(done)
		tick := time.NewTicker(e.cfg.RegistryInterval)
		defer tick.Stop()
		if err := e.registryOnce(ctx); err != nil {
			log.Warn(ctx, log.TagAppDef, "xxl-job registry failed", log.Err(err))
		}
		for {
			select {
			case <-tick.C:
				if err := e.registryOnce(ctx); err != nil {
					log.Warn(ctx, log.TagAppDef, "xxl-job registry failed", log.Err(err))
				}
			case <-stop:
				return
			}
		}
	}()
	return true
}

// stopRegistry ends the registration/heartbeat loop and waits for it to exit.
// It reports whether a loop was running, so Stop only de-registers an executor
// that actually registered.
func (e *Executor) stopRegistry() bool {
	e.mu.Lock()
	e.stopped = true
	stop, done := e.regStop, e.regDone
	e.regStop, e.regDone = nil, nil
	e.mu.Unlock()
	if stop == nil {
		return false
	}
	close(stop)
	<-done
	return true
}

// registryOnce POSTs one registration/heartbeat to every admin address.
func (e *Executor) registryOnce(ctx context.Context) error {
	return e.postAdmin(ctx, "/api/registry", RegistryParam{
		RegistryGroup: "EXECUTOR",
		RegistryKey:   e.cfg.AppName,
		RegistryValue: fmt.Sprintf("http://%s:%d/", e.ip, e.cfg.Port),
	})
}

// registryRemove de-registers the executor from every admin.
func (e *Executor) registryRemove(ctx context.Context) error {
	return e.postAdmin(ctx, "/api/registry/remove", RegistryParam{
		RegistryGroup: "EXECUTOR",
		RegistryKey:   e.cfg.AppName,
		RegistryValue: fmt.Sprintf("http://%s:%d/", e.ip, e.cfg.Port),
	})
}

// outboundIP returns this host's preferred outbound address, for the
// registration value the admin must be able to dial back to.
func outboundIP() (string, error) {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "", err
	}
	defer conn.Close()
	addr := conn.LocalAddr().(*net.UDPAddr)
	return addr.IP.String(), nil
}

// ensureLogDir creates the task-log directory if absent.
func ensureLogDir(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

// readLog returns the task log slice the admin asked for, or an error.
func readLog(dir, logID string, fromLine int) (content string, toLine int, end bool, err error) {
	b, err := os.ReadFile(filepath.Join(dir, logID+".log"))
	if os.IsNotExist(err) {
		return "", 0, true, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if fromLine >= len(lines) {
		return "", len(lines), true, nil
	}
	toLine = len(lines)
	return strings.Join(lines[fromLine:], "\n"), toLine, true, nil
}

// unused: strconv/time kept for the doc example of the protocol timestamps.
var _ = strconv.Itoa
var _ = time.Now
