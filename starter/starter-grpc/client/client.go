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

package StarterGRPCClient

import (
	"errors"

	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"google.golang.org/grpc"
)

// Client is the gRPC client bean one entry under ${spring.grpc-client}
// contributes. It embeds the assembled *grpc.ClientConn, so generated stubs
// (proto.NewXxxClient(c)) and every other grpc.ClientConnInterface consumer
// take it directly. Construction happens in [Driver.CreateClient]; Close is the
// bean's destroy hook and releases the governance executor and the discovery
// selection chain together with the connection.
type Client struct {
	*grpc.ClientConn
	exec    chain.Executor
	release func()
}

// newClient wraps an assembled connection with the resources it owns.
func newClient(conn *grpc.ClientConn, exec chain.Executor, release func()) *Client {
	return &Client{ClientConn: conn, exec: exec, release: release}
}

// Close closes the connection, releases the load-balancing chain registered at
// construction (if the entry routes through discovery) and closes the
// governance executor.
func (c *Client) Close() error {
	var errs []error
	if c.ClientConn != nil {
		errs = append(errs, c.ClientConn.Close())
	}
	if c.release != nil {
		c.release()
	}
	if c.exec != nil {
		errs = append(errs, c.exec.Close())
	}
	return errors.Join(errs...)
}

// GovernLabel is the governance label an entry whose service name is service
// follows: `grpc:<service>`. It is exported so a rule can be written against
// exactly it instead of a hand-spelled copy that may drift. An entry addressed
// only by a fixed address follows the same convention with its addr:
// `grpc:<addr>`.
func GovernLabel(service string) string {
	return label.ServiceLabel("grpc", service)
}
