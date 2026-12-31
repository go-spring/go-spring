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

// Package StarterK8s is the shared Kubernetes adapter for the k8s-backed
// starters (config, discovery, lock): the ONE definition of how a REST config
// and a clientset are obtained — in-cluster when no kubeconfig is given,
// otherwise from the named file — together with the one seam every consumer
// needs around that client: client-go's klog output is routed into the gs log
// pipeline at package init.
//
// It is a COMPONENT starter, not a leaf one: it registers no bean and starts no
// goroutine; importing it only declares one log tag and installs the klog
// bridge, neither of which produces output on its own. A capability starter
// embeds [Settings] anonymously in its own config block, calls [NewClientset]
// from its own constructor, and keeps owning its client.
//
// There is deliberately no probe helper: [NewClientset] does not dial, and the
// first real API call is the reachability check — it also covers RBAC, which a
// health endpoint could not. See README.md for connection settings and the
// maintainer checklist.
package StarterK8s

import (
	"go-spring.org/log"
	logradapter "go-spring.org/log/adapters/logr"
	"go-spring.org/stdlib/errutil"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/klog/v2"
)

// k8sTag receives client-go's log lines. It is declared at package init
// because log.RegisterTag panics once the log system has been refreshed.
var k8sTag = log.RegisterRPCTag("k8s", "")

// klog is process-global and client-go may log as soon as a client exists, so
// install the bridge at package init instead of asking callers to time it.
func init() {
	klog.SetLogger(logradapter.Logger(k8sTag))
}

// restConfig resolves the single connection decision this package owns: an
// explicit kubeconfig file when one is configured, otherwise the in-cluster
// ServiceAccount config. It reads files but never dials. It stays unexported
// because no consumer outside this package needs a *rest.Config; exporting it
// would add a second public path to that one decision.
func restConfig(s Settings) (*rest.Config, error) {
	if s.Kubeconfig != "" {
		cfg, err := clientcmd.BuildConfigFromFlags("", s.Kubeconfig)
		if err != nil {
			return nil, errutil.Explain(err, "k8s: load kubeconfig %q failed", s.Kubeconfig)
		}
		return cfg, nil
	}

	cfg, err := rest.InClusterConfig()
	if err != nil {
		return nil, errutil.Explain(err, "k8s: load in-cluster config failed (set kubeconfig when running outside a cluster)")
	}
	return cfg, nil
}

// NewClientset builds a Kubernetes clientset from s and hands it to the
// caller; this layer keeps no reference and runs no lifecycle. Config reading
// is eager, so a missing ServiceAccount or an unreadable kubeconfig fails here
// instead of on first use. It does not dial: the first real API call is the
// reachability check, and it covers the RBAC failures a health endpoint cannot.
func NewClientset(s Settings) (kubernetes.Interface, error) {
	cfg, err := restConfig(s)
	if err != nil {
		return nil, err
	}
	cli, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, errutil.Explain(err, "k8s: build clientset for %s failed", cfg.Host)
	}
	return cli, nil
}
