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

// Package components serves the actuator's component catalog: the
// starter.Component declarations the process has registered. The catalog lists
// what each component owns — its configuration prefixes, bound config types and
// exported bean types — so operators and tooling can answer "what is wired in
// this process" without reading the code.
package components

import (
	"encoding/json"
	"net/http"
	"reflect"

	"go-spring.org/spring/starter"
)

// Handler serves the component catalog as JSON.
type Handler struct{}

// NewHandler returns a handler over the process-wide registry. The registry is
// read per request, so a component registered after startup is reported.
func NewHandler() *Handler {
	return &Handler{}
}

func (*Handler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	out := Response{Components: make([]ComponentView, 0)}
	for _, c := range starter.Descriptors() {
		out.Components = append(out.Components, ComponentView{
			Name:    c.Name,
			Kind:    c.Kind,
			Claims:  claimsOf(c.Claims),
			Configs: typeNames(c.Configs),
			Schema:  c.Schema,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// Response is the JSON body of the /components endpoint.
type Response struct {
	Components []ComponentView `json:"components"`
}

// ComponentView is one starter.Component declaration in the response.
type ComponentView struct {
	Name    string          `json:"name"`
	Kind    string          `json:"kind"`
	Claims  []ClaimView     `json:"claims"`
	Configs []string        `json:"configs"`
	Schema  *starter.Schema `json:"schema,omitempty"`
}

// ClaimView is one configuration prefix a component claims.
type ClaimView struct {
	Prefix  string `json:"prefix"`
	Backend string `json:"backend,omitempty"`
}

func claimsOf(claims []starter.Claim) []ClaimView {
	out := make([]ClaimView, 0, len(claims))
	for _, c := range claims {
		out = append(out, ClaimView{Prefix: c.Prefix, Backend: c.Backend})
	}
	return out
}

func typeNames(ts []reflect.Type) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.String())
	}
	return out
}
