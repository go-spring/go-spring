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

// Command gs-console is an external gs tool that serves a local web workbench
// for editing, validating, and publishing Go-Spring's six governance rule
// documents (loadbalance, timeoutretry, ratelimit, circuitbreaker, admission,
// fault) to file, etcd, or Nacos backends, and inspecting convergence via an
// instance's actuator /governance endpoint.
//
// It follows the gs external-tool protocol (see gs/gs/tool/tool.go): the
// binary is named "gs-console", lives next to the gs binary, and prints a
// two-line description/version pair for `gs-console --version`.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// ToolVersion is the version reported by `gs-console --version`.
const ToolVersion = "v0.1.0"

// toolDesc is the short description reported by `gs-console --version`.
const toolDesc = "A local web console for editing, validating, and publishing governance rules."

// defaultAddr is the preferred listen address; when --addr is not set and the
// default port is busy, an OS-assigned loopback port is chosen instead.
const defaultAddr = "127.0.0.1:8640"

func main() {
	log.SetFlags(log.Ltime)
	cmd := newRootCmd()
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "gs-console: %v\n", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var (
		showVersion bool
		addr        string
		noOpen      bool
		verbosity   int
	)

	cmd := &cobra.Command{
		Use:           "gs-console",
		Short:         toolDesc,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(c *cobra.Command, _ []string) error {
			if showVersion {
				fmt.Fprintln(c.OutOrStdout(), toolDesc)
				fmt.Fprintln(c.OutOrStdout(), ToolVersion)
				return nil
			}
			if verbosity >= 1 {
				log.Printf("[DEBUG] argv: %s", strings.Join(os.Args, " "))
			}
			explicitAddr := c.Flags().Changed("addr")
			return runServer(c.Context(), addr, explicitAddr, noOpen, verbosity)
		},
	}

	cmd.Flags().BoolVar(&showVersion, "version", false, "display tool description and version")
	cmd.Flags().StringVar(&addr, "addr", defaultAddr, "listen address (host:port)")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "do not automatically open the browser")
	cmd.Flags().CountVarP(&verbosity, "verbose", "v", "increase verbosity (-v for argv/requests, -vv for payload details)")

	return cmd
}

func runServer(parent context.Context, addr string, explicitAddr, noOpen bool, verbosity int) error {
	ln, err := listen(addr, explicitAddr)
	if err != nil {
		return errutil.Explain(err, "listen %s failed", addr)
	}
	url := fmt.Sprintf("http://%s/", ln.Addr().String())
	log.Printf("[INFO] gs-console serving at %s", url)

	srv := &http.Server{
		Handler:           NewServer(NewDispatcher(), verbosity).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	goutil.Go(ctx, func(ctx context.Context) {
		<-ctx.Done()
		log.Printf("[INFO] gs-console shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}, goutil.InheritCancel)

	if !noOpen {
		openBrowser(url)
	}

	if err = srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errutil.Explain(err, "http server failed")
	}
	return nil
}

// listen binds addr, falling back to an ephemeral loopback port when addr was
// not explicitly requested by the user and the default port is busy.
func listen(addr string, explicit bool) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil || explicit {
		return ln, err
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

// openBrowser best-effort opens url in the user's default browser.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
