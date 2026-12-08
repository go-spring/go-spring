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

package main

import (
	"go-spring.org/cloud/governance/capability/source"
	govfault "go-spring.org/cloud/governance/controlplane/fault"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	govlb "go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/stdlib/errutil"
)

// ValidateDoc parses and binds data through the exact [source.Parse] function
// used by governance source starters. name identifies the document (file path,
// etcd key, or Nacos dataId) for format inference and error messages; format
// overrides the extension when non-empty.
//
// Validation covers syntax, property binding, field expr checks, and each root
// type's Validate() method. Process-local runtime checks (such as whether a
// given process registered a custom limiter implementation) still happen on the
// target instance during Apply.
func ValidateDoc(root, name, format string, data []byte) error {
	if name == "" {
		name = root + ".yaml"
	}
	var err error
	switch root {
	case "loadbalance":
		_, err = source.Parse[govlb.Settings](name, data, format)
	case "timeoutretry":
		_, err = source.Parse[resilience.TimeoutRetrySettings](name, data, format)
	case "ratelimit":
		_, err = source.Parse[resilience.RateLimitSettings](name, data, format)
	case "circuitbreaker":
		_, err = source.Parse[resilience.BreakerSettings](name, data, format)
	case "admission":
		_, err = source.Parse[admission.Settings](name, data, format)
	case "fault":
		_, err = source.Parse[govfault.Document](name, data, format)
	default:
		return errutil.Explain(nil, "unknown governance root %q", root)
	}
	return err
}
