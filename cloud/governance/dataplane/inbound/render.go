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

package inbound

import (
	"fmt"
	"net/http"

	"go-spring.org/cloud/governance/dataplane/inbound/admission"
)

// HTTPStatus maps an inbound refusal to the HTTP status a client can act on:
// rate/bulkhead rejections are 429; an injected fault answers with the status
// the rule declared (a 4xx/5xx — the handler never ran), defaulting to 503.
//
// The mapping belongs here, beside the verdict it renders, rather than in each
// HTTP server starter: the refusal word is the inbound plane's, and every
// framework must answer it the same way.
func HTTPStatus(ref *Refusal) int {
	if ref.Verdict() == admission.VerdictFaultInjected {
		if s := ref.Fault().Status; s != 0 {
			return s
		}
		return http.StatusServiceUnavailable
	}
	return http.StatusTooManyRequests
}

// ErrHTTP5xx is the failure signal a handler-emitted 5xx carries into the
// request record and the span status.
type ErrHTTP5xx struct {
	Code int
}

// Error implements error.
func (e ErrHTTP5xx) Error() string { return fmt.Sprintf("http: server returned %d", e.Code) }
