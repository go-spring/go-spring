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

// Package StarterConfigFile integrates local filesystem configuration as
// hot-reloadable configuration sources for Go-Spring. One blank-import registers
// two providers that share a single watch + refresh bridge:
//
//   - "file-watch" (file.go) — one configuration document per import (a
//     ConfigMap key holding application.yaml), parsed by extension. Layered
//     overrides compose via spring.config.import order; it never merges a directory.
//   - "configtree" (configtree.go) — a directory of scalar key files (a Secret /
//     env-style ConfigMap mount). Each leaf file maps to one property keyed by
//     its dotted relative path, valued by its unparsed content.
//
// Both watch the parent directory (never the file itself), so the kubelet's
// atomic "..data" symlink swap on a Kubernetes ConfigMap/Secret update is
// detected and turned into a live property refresh without a restart.
//
// This starter covers local file/volume watching only. Remote configuration
// centers (Nacos, etcd, Consul) are separate starters.
package StarterConfigFile

import (
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes. The two providers are
	// selected by the import source string, not by a bound config prefix, so there
	// is no claim; the configuration shape is declared rather than derived from a
	// Config struct.
	starter.Component("config-file",
		starter.Kind("config"),
		starter.ConfigSchema(&starter.Schema{
			Title: "spring.config.import (file-watch, configtree)",
			Type:  "object",
			Description: "The file-watch and configtree providers have no bound prefix and no query " +
				"parameters. file-watch reads one configuration document: " +
				"spring.config.import=optional:file-watch:<file-path>. configtree reads a directory " +
				"of scalar key files: spring.config.import=optional:configtree:<dir-path>.",
		}),
	)
	treeCtrl := newConfigTreeCtrl()
	fileCtrl := newFileWatchCtrl()
	conf.RegisterProvider("configtree", treeCtrl)
	conf.RegisterProvider("file-watch", fileCtrl)
	gs.Provide(func() refresh.Reporter { return fileCtrl }).Name("config.file.watch.refresh-reporter")
	gs.Provide(func() refresh.Reporter { return treeCtrl }).Name("config.file.tree.refresh-reporter")
}
