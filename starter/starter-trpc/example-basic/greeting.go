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
	"context"

	"trpc.group/trpc-go/trpc-go/filter"
	"trpc.group/trpc-go/trpc-go/plugin"
)

// greetingPlugin is a tRPC-Go plugin in the ecosystem's own shape: it reads
// its node under "plugins" in trpc_go.yaml when the framework sets it up,
// and registers the server filter that hands the greeting word to handlers.
type greetingPlugin struct {
	word string
}

func (*greetingPlugin) Type() string { return "greeting" }

func (p *greetingPlugin) Setup(name string, dec plugin.Decoder) error {
	var cfg struct {
		Word string `yaml:"word"`
	}
	if err := dec.Decode(&cfg); err != nil {
		return err
	}
	p.word = cfg.Word
	filter.Register("greeting", greetingFilter(p.word), nil)
	return nil
}

func init() {
	plugin.Register("default", &greetingPlugin{})
}

type greetingKey struct{}

// greetingFilter is the server filter the plugin registers: it runs before
// the handler and puts the configured word on the request context.
func greetingFilter(word string) filter.ServerFilter {
	return func(ctx context.Context, req interface{}, next filter.ServerHandleFunc) (interface{}, error) {
		return next(context.WithValue(ctx, greetingKey{}, word), req)
	}
}

// greetingWord returns the word the plugin configured, empty without the filter.
func greetingWord(ctx context.Context) string {
	word, _ := ctx.Value(greetingKey{}).(string)
	return word
}
