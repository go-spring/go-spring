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

package StarterK8s

import (
	"go-spring.org/stdlib/errutil"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// RESTConfig selects in-cluster config or an explicit kubeconfig file: the one
// place that choice is made. It reads files but does not dial.
func RESTConfig(s Settings) (*rest.Config, error) {
	if s.Kubeconfig != "" {
		cfg, err := clientcmd.BuildConfigFromFlags("", s.Kubeconfig)
		if err != nil {
			return nil, errutil.Explain(err, "k8s: load kubeconfig %q", s.Kubeconfig)
		}
		return cfg, nil
	}
	cfg, err := rest.InClusterConfig()
	if err != nil {
		return nil, errutil.Explain(err, "k8s: in-cluster config (set kubeconfig when running outside a cluster)")
	}
	return cfg, nil
}

// NewClientset builds a Kubernetes clientset from s. It reads the config
// eagerly, so a missing ServiceAccount or bad kubeconfig fails here rather
// than on first use; the caller owns the client.
func NewClientset(s Settings) (kubernetes.Interface, error) {
	cfg, err := RESTConfig(s)
	if err != nil {
		return nil, err
	}
	cli, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, errutil.Explain(err, "k8s: build clientset")
	}
	return cli, nil
}
