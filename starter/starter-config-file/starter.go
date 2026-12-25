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
	gs.Provide(func() refresh.Reporter { return fileCtrl }).Name("configFileWatchRefreshReporter")
	gs.Provide(func() refresh.Reporter { return treeCtrl }).Name("configTreeRefreshReporter")
}
