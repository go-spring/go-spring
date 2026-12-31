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

// Package StarterGovernanceK8s adapts Kubernetes ConfigMaps as a governance
// rule source:
//
//	spring.governance.source.backend=k8s
//	spring.governance.source.namespace=default
//	spring.governance.source.app-name=order
//
// Each root's locator defaults to <app-name>-governance/<root>.yaml, where the
// left side is the ConfigMap name and the right side the data key. An explicit
// spring.governance.source.key.<root> entry overrides it. A missing explicit
// document fails startup; a missing derived one leaves the root unconfigured.
// Changes are watched through a client-go informer.
package StarterGovernanceK8s

import (
	"context"
	"reflect"
	"time"

	"go-spring.org/cloud/governance/capability/source"
	_ "go-spring.org/cloud/governance/controlplane/admission"
	_ "go-spring.org/cloud/governance/controlplane/circuitbreaker"
	"go-spring.org/cloud/governance/controlplane/fault"
	_ "go-spring.org/cloud/governance/controlplane/loadbalance"
	_ "go-spring.org/cloud/governance/controlplane/ratelimit"
	_ "go-spring.org/cloud/governance/controlplane/timeoutretry"
	govadmission "go-spring.org/cloud/governance/dataplane/inbound/admission"
	govloadbalance "go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	StarterK8s "go-spring.org/starter-k8s"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/randutil"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

var starterTag = log.RegisterAppTag("governance", "k8s")

const (
	sourcePrefix = "spring.governance.source"
	keyPrefix    = "spring.governance.source.key"
	watchSync    = 30 * time.Second
)

var governanceRoots = map[string]func(gs.BeanProvider, string, string, string, bool){
	"loadbalance":    provideK8sSource[govloadbalance.Settings],
	"timeoutretry":   provideK8sSource[resilience.TimeoutRetrySettings],
	"ratelimit":      provideK8sSource[resilience.RateLimitSettings],
	"circuitbreaker": provideK8sSource[resilience.BreakerSettings],
	"admission":      provideK8sSource[govadmission.Settings],
	"fault":          provideK8sSource[fault.Document],
}

func init() {
	starter.Component("governance-k8s",
		starter.Kind("governance"),
		starter.Claims("${spring.governance.source}", "k8s"),
		starter.Config[transportConfig](),
	)
	// One module owns the source block: a configured block without a backend is
	// a configuration error, a block naming another backend belongs to that
	// starter, and the rest binds and registers this backend.
	gs.Module(gs.OnProperty(sourcePrefix), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		if v, _ := p.Value(sourcePrefix + ".backend"); v != "k8s" {
			if v != "" {
				return nil
			}
			return errutil.Explain(nil, "governance k8s source: %q is required", sourcePrefix+".backend")
		}
		var c transportConfig
		if err := conf.Bind(p, &c, "${spring.governance.source}"); err != nil {
			return err
		}
		plans, err := planRoots(c, p)
		if err != nil {
			return err
		}
		for _, pl := range plans {
			governanceRoots[pl.root](r, pl.root, pl.name, pl.dataKey, pl.optional)
		}
		r.Provide(newK8sHub, gs.ValueArg(c)).Name("governance-k8s.hub")
		return nil
	})
}

// rootPlan is one configured governance root and its resolved location.
type rootPlan struct {
	root     string
	name     string
	dataKey  string
	optional bool
}

// planRoots validates the explicit key table and resolves every root's
// locator, deriving it from app-name when the root has no explicit entry.
func planRoots(c transportConfig, p flatten.Storage) ([]rootPlan, error) {
	children := map[string]struct{}{}
	p.MapKeys(keyPrefix, children)
	for root := range children {
		if _, ok := governanceRoots[root]; !ok {
			return nil, errutil.Explain(nil,
				"governance k8s source: unknown root %q (want loadbalance, timeoutretry, ratelimit, circuitbreaker, admission or fault)", root)
		}
		if v, _ := p.Value(keyPrefix + "." + root); v == "" {
			return nil, errutil.Explain(nil, "governance k8s source: root %q has an empty key", root)
		}
	}

	var plans []rootPlan
	for _, e := range []struct{ root, key string }{
		{"loadbalance", c.Key.Loadbalance},
		{"timeoutretry", c.Key.TimeoutRetry},
		{"ratelimit", c.Key.RateLimit},
		{"circuitbreaker", c.Key.CircuitBreaker},
		{"admission", c.Key.Admission},
		{"fault", c.Key.Fault},
	} {
		key, optional := e.key, false
		if key == "" {
			if c.AppName == "" {
				continue
			}
			key, optional = defaultKey(c.AppName, e.root), true
		}
		name, dataKey, err := parseLocator(key)
		if err != nil {
			return nil, errutil.Explain(err, "governance k8s source: root %q", e.root)
		}
		plans = append(plans, rootPlan{root: e.root, name: name, dataKey: dataKey, optional: optional})
	}
	if len(plans) == 0 {
		return nil, errutil.Explain(nil,
			"governance k8s source: backend is k8s but neither %q nor %q has entries",
			keyPrefix, sourcePrefix+".app-name")
	}
	return plans, nil
}

func provideK8sSource[T any](r gs.BeanProvider, root, name, dataKey string, optional bool) {
	r.Provide(func(cp context.Context, hub *k8sHub) (*K8sSource[T], error) {
		return newK8sSource[T](cp, hub, name, dataKey, optional)
	}, gs.ContextArg()).
		Name("governance-k8s." + root).
		Init((*K8sSource[T]).Init).
		Destroy((*K8sSource[T]).Close).
		As[source.Source[T]]().
		Caller(1)
}

type k8sHub struct {
	cli       kubernetes.Interface
	namespace string
	format    string
}

func newK8sHub(c transportConfig) (*k8sHub, error) {
	cli, err := StarterK8s.NewClientset(c.Settings)
	if err != nil {
		return nil, errutil.Explain(err, "governance k8s source: create clientset failed")
	}
	return &k8sHub{cli: cli, namespace: c.Namespace, format: c.Format}, nil
}

// K8sSource is a source.Source[T] backed by one ConfigMap data key. The
// initial read seeds the snapshot; an informer then re-parses each update.
type K8sSource[T any] struct {
	hub     *k8sHub
	name    string
	dataKey string
	format  string
	stop    chan struct{}

	*source.PushSource[T]
}

func newK8sSource[T any](seedCtx context.Context, hub *k8sHub, name, dataKey string, optional bool) (*K8sSource[T], error) {
	format := sourceFormat(hub.format, dataKey)
	ctx, cancel := context.WithTimeout(seedCtx, 5*time.Second)
	defer cancel()
	cm, err := hub.cli.CoreV1().ConfigMaps(hub.namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if optional && apierrors.IsNotFound(err) {
			ps := source.NewPushSource(*new(T), "k8s:"+hub.namespace+"/"+name+"#"+dataKey)
			return &K8sSource[T]{hub: hub, name: name, dataKey: dataKey, format: format, PushSource: ps}, nil
		}
		return nil, errutil.Explain(err, "governance k8s source: get configmap %s/%s failed", hub.namespace, name)
	}
	doc, ok := cm.Data[dataKey]
	if !ok || doc == "" {
		if optional {
			ps := source.NewPushSource(*new(T), "k8s:"+hub.namespace+"/"+name+"#"+dataKey)
			return &K8sSource[T]{hub: hub, name: name, dataKey: dataKey, format: format, PushSource: ps}, nil
		}
		return nil, errutil.Explain(nil, "governance k8s source: %s/%s key %s is empty", hub.namespace, name, dataKey)
	}
	cfg, err := source.Parse[T](dataKey, []byte(doc), format)
	if err != nil {
		return nil, err
	}
	ps := source.NewPushSource(cfg, "k8s:"+hub.namespace+"/"+name+"#"+dataKey)
	ps.Push(seedCtx, source.Snapshot[T]{
		Value:   cfg,
		Version: cm.ResourceVersion,
	})
	return &K8sSource[T]{hub: hub, name: name, dataKey: dataKey, format: format, PushSource: ps}, nil
}

// Init starts the informer (the gs bean lifecycle hook) and blocks until its
// first list has synced, for up to [watchSync]. A sync that does not complete
// in time fails the init instead of leaving a source that watches nothing.
// The wait is deliberate: the first list replays the ConfigMap as it is now,
// so a change that landed between the constructor's Get and this call is
// applied rather than lost. This runs before the ready signal, so it delays
// only startup, and a cluster that cannot answer within the bound is an
// environment problem that startup reports rather than works around.
func (s *K8sSource[T]) Init() error {
	factory := informers.NewSharedInformerFactoryWithOptions(
		s.hub.cli,
		0,
		informers.WithNamespace(s.hub.namespace),
		informers.WithTweakListOptions(func(opts *metav1.ListOptions) {
			opts.FieldSelector = "metadata.name=" + s.name
		}),
	)
	informer := factory.Core().V1().ConfigMaps().Informer()
	handler := cache.ResourceEventHandlerFuncs{
		AddFunc:    func(obj any) { s.applyObject(obj) },
		UpdateFunc: func(_, newObj any) { s.applyObject(newObj) },
		DeleteFunc: func(any) {
			log.Warn(log.RootFields(), starterTag,
				"governance k8s configmap deleted; keeping last good config",
				log.String("namespace", s.hub.namespace), log.String("configmap", s.name))
		},
	}
	if _, err := informer.AddEventHandler(handler); err != nil {
		return errutil.Explain(err, "governance k8s source: add event handler failed")
	}

	stop := make(chan struct{})
	s.stop = stop
	factory.Start(stop)
	synced := make(chan bool, 1)
	go func() { synced <- cache.WaitForCacheSync(stop, informer.HasSynced) }()
	select {
	case ok := <-synced:
		if !ok {
			close(stop)
			return errutil.Explain(nil, "governance k8s source: informer stopped before cache sync")
		}
	case <-time.After(watchSync):
		close(stop)
		return errutil.Explain(nil, "governance k8s source: cache sync timed out after %s", watchSync)
	}
	return nil
}

func (s *K8sSource[T]) Close() error {
	if s.stop != nil {
		close(s.stop)
		s.stop = nil
	}
	return nil
}

func (s *K8sSource[T]) applyObject(obj any) {
	cm, ok := obj.(*corev1.ConfigMap)
	if !ok || cm.Name != s.name {
		return
	}
	doc, ok := cm.Data[s.dataKey]
	if !ok || doc == "" {
		log.Warn(log.RootFields(), starterTag,
			"governance k8s configmap key is empty; keeping last good config",
			log.String("namespace", s.hub.namespace), log.String("configmap", s.name), log.String("key", s.dataKey))
		return
	}
	s.apply(cm.ResourceVersion, doc)
}

func (s *K8sSource[T]) apply(version, doc string) {
	ctx := log.RootFields(
		log.String("source", "k8s"),
		log.String("namespace", s.hub.namespace),
		log.String("configmap", s.name),
		log.String("key", s.dataKey),
		log.String("trace_id", randutil.Hex(16)),
	)
	cfg, err := source.Parse[T](s.dataKey, []byte(doc), s.format)
	if err != nil {
		log.Error(ctx, starterTag, err, "governance k8s source got an invalid document (keeping last good config)")
		return
	}
	if reflect.DeepEqual(s.Snapshot().Value, cfg) {
		return
	}
	s.Push(ctx, source.Snapshot[T]{Value: cfg, Version: version})
}
