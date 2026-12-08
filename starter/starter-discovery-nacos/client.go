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

package StarterDiscoveryNacos

import (
	"context"

	"github.com/nacos-group/nacos-sdk-go/v2/model"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

// namingClient is the narrow view of the shared Nacos naming client these
// halves drive: exactly the calls the registry and the discovery cache make.
// It is consumer-side on purpose — the production value is the concrete
// *nacosstarter.NamingClient, while the non-live tests stand in an in-process
// double to pin timing no real server can be asked for on cue (a push landing
// mid-resolve, a deregister racing a re-register).
type namingClient interface {
	RegisterInstance(ctx context.Context, p vo.RegisterInstanceParam) (bool, error)
	DeregisterInstance(ctx context.Context, p vo.DeregisterInstanceParam) (bool, error)
	UpdateInstance(ctx context.Context, p vo.UpdateInstanceParam) (bool, error)

	SelectInstances(ctx context.Context, p vo.SelectInstancesParam) ([]model.Instance, error)
	Subscribe(ctx context.Context, p *vo.SubscribeParam) error
	Unsubscribe(ctx context.Context, p *vo.SubscribeParam) error
	GetAllServicesInfo(ctx context.Context, p vo.GetAllServiceInfoParam) (model.ServiceList, error)

	// Probe is the shared startup/health connectivity check; namespace and
	// group are the capability's own scoping.
	Probe(ctx context.Context, namespace, group string) error

	Close() error
}
