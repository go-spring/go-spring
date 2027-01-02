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
	"context"

	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// Driver assembles one gRPC client entry. It is a CONTAINER BEAN: the starter
// registers the bundled [DefaultDriver] unconditionally, and a company or
// umbrella starter may contribute its own Driver bean — the entry's ${driver}
// key decides which one a client is built through.
//
// CreateClient returns the module's exported [Client], complete: the
// connection carries its transport credentials, the default unary governance
// interceptor, and — for a discovery-routed entry — a load-balancing chain
// registered with the manager at construction, so it follows the label's
// governance pushes from the first call. runtime is the container's runtime,
// the family's sole injection point. name is the config entry's key and is
// opaque to the driver.
type Driver interface {
	CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Client, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct{}

// serviceConfig selects the stateless [balancerName] balancer. The strategy is
// not encoded here — it travels with the connection's selection, which the
// resolver attached to the addresses (see [balancerName]).
const serviceConfig = `{"loadBalancingConfig":[{"` + balancerName + `":{}}]}`

// CreateClient assembles a connection for one entry.
//
// A discovery-routed entry (runtime.UsesDiscovery reports true) builds its
// resolver over the named discovery backend and registers its load-balancing
// chain with runtime.LoadBalance at construction — the manager's phase
// contract expects chains registered at wiring and released by [Client.Close],
// so a later entry on the same service label fails here instead of silently
// forking selection state. A fixed-address entry (or mesh mode, where the
// sidecar owns discovery and load balancing) dials Addr directly with gRPC's
// own resolver and picker.
func (DefaultDriver) CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Client, error) {
	if runtime == nil || runtime.Resilience == nil {
		return nil, errutil.Explain(nil, "grpc-client: entry %q needs the outbound runtime (with its resilience manager); a hand-built client must supply one", name)
	}
	service := label.ServiceLabel("grpc", config.ServiceName, config.Addr)
	exec := runtime.ExecutorFor("grpc", service, nil, config.TimeoutRetry)

	tlsCfg, err := config.TLS.BuildClient()
	if err != nil {
		_ = exec.Close()
		return nil, errutil.Explain(err, "grpc-client: entry %q tls", name)
	}
	var creds credentials.TransportCredentials = insecure.NewCredentials()
	if tlsCfg != nil {
		creds = credentials.NewTLS(tlsCfg)
	}
	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(creds),
		grpc.WithChainUnaryInterceptor(guardUnary(exec, service, runtime.Traffic)),
	}

	target := config.Addr
	var release func()
	if runtime.UsesDiscovery(config.ServiceName) {
		if config.Discovery == "" {
			_ = exec.Close()
			return nil, errutil.Explain(nil,
				"grpc-client: entry %q routes by service-name but sets no discovery backend (set its ${discovery} to the name of a discovery backend bean)", name)
		}
		if _, ok := runtime.Directory.Get(config.Discovery); !ok {
			_ = exec.Close()
			return nil, errutil.Explain(nil,
				"grpc-client: entry %q routes by service-name but cites discovery backend %q, which names no bean", name, config.Discovery)
		}
		// Registering the chain with the manager IS the subscription: the manager
		// hands the chain the selection in force for the label now and rebuilds
		// its generation on every push. It happens here, at wiring, because the
		// manager's registration table is written at wiring and read on the push
		// loop; see loadbalance.Manager.
		sel, err := newConnState(service, runtime.LoadBalance)
		if err != nil {
			_ = exec.Close()
			return nil, errutil.Explain(err, "grpc-client: entry %q service %q", name, config.ServiceName)
		}
		release = sel.chain.Release
		target = Scheme + "://" + config.Discovery + "/" + config.ServiceName
		opts = append(opts,
			grpc.WithResolvers(resolverBuilder{dir: runtime.Directory, sel: sel}),
			grpc.WithDefaultServiceConfig(serviceConfig),
		)
	} else if config.Addr == "" {
		_ = exec.Close()
		return nil, errutil.Explain(nil, "grpc-client: entry %q has no addr and in-process discovery does not apply", name)
	}

	conn, err := grpc.NewClient(target, opts...)
	if err != nil {
		if release != nil {
			release()
		}
		_ = exec.Close()
		return nil, errutil.Explain(err, "grpc-client: entry %q dial %q", name, target)
	}
	return newClient(conn, exec, release), nil
}

// guardUnary runs every unary RPC through the entry's governance executor,
// declaring its operation and retry class. The gRPC balancer picker still owns
// endpoint selection, so the executor is built without a picker.
func guardUnary(exec chain.Executor, service string, prop traffic.Propagator) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		op := operation(ctx, prop, service, method)
		_, err := chain.Run(ctx, exec, op, func(callCtx context.Context, _ chain.Peer) (struct{}, error) {
			return struct{}{}, invoker(callCtx, method, req, reply, cc, opts...)
		}, callOptions...)
		return err
	}
}
