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

// Package StarterGoZeroREST runs one go-zero REST server as a Go-Spring starter
// bean, following go-zero's own model: a native RestConf and one server per
// process. The "${spring.go-zero-rest}" block becomes one [ServerStarter]
// bean, named "go-zero-rest" and exported as a gs.Server.
//
// # Configuration
//
// The starter binds the endpoint and points at a native go-zero config file:
//
//	spring.go-zero-rest.addr=127.0.0.1:8888
//	spring.go-zero-rest.config-file=etc/api.yaml
//
// [Config] carries the listen address, an optional service name and the native
// config file. The file is loaded with go-zero's own conf.Load, so its key
// names, embedded ServiceConf fields and `json:"default=..."` values behave
// exactly as go-zero documents them. It is the one path for every RestConf
// field: TLS, timeouts, max connections/bytes, the built-in middleware
// switches, the tracing and metrics agents. There is no second, code-level
// mirror of those fields.
//
// Addr always owns the endpoint: the file's Host and Port are replaced. Name
// overrides the file's Name; when neither is set the service is called
// "go-zero". Without a file, go-zero's defaults still apply, because conf.Load
// and the starter's no-file path both start from the same defaults.
//
// The process requires exactly one [Server] bean, named "go-zero-rest", and a
// process with no Server bean fails construction. There is no selection key.
// The bundled [NewInstance] is the standard assembly — the native RestConf,
// nothing mounted — and it is not registered as a bean. The application's
// Server bean calls it and mounts its routes on what comes back:
//
//	type apiServer struct{ ctrl *Controller }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config, nil)
//		if err != nil {
//			return nil, err
//		}
//		routes(instance.REST, s.ctrl)
//		return instance, nil
//	}
//
//	gs.Provide(func(ctrl *Controller) Server { return &apiServer{ctrl} }).Name("go-zero-rest")
//
// The starter wraps the returned [Instance] as the [ServerStarter], which owns
// the lifecycle.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. Routes,
// middleware ([rest.Server].Use) and the native rest.RunOptions live in the
// Server bean. A Server bean that needs rest.RunOptions — custom 404/405
// handlers, CORS, file or metrics routes — passes them to [NewInstance], and
// RestConf fields are not options: they belong to the native config file.
//
// NewInstance takes the process-wide *service.ServiceConf as its second
// argument and applies it on top of the file's. A Server bean that wants it
// injects it itself as an optional bean, which is nil when the process sets
// no spring.go-zero.config-file:
//
//	gs.Provide(func(shared *service.ServiceConf) Server { return &apiServer{shared} }, gs.TagArg("?")).Name("go-zero-rest")
//
// A bare gs.TagArg("?") binds to the first parameter; when the constructor has
// other parameters before shared, mark its position with gs.IndexArg:
//
//	gs.Provide(func(g *Greeter, shared *service.ServiceConf) Server { ... },
//		gs.IndexArg(1, gs.TagArg("?"))).Name("go-zero-rest")
//
// The lifecycle contract is the starter's: [ServerStarter.Run] starts the
// server after the readiness signal, [ServerStarter.Stop] runs go-zero's
// shutdown phase. Never branch on the name a Server bean is handed;
// per-process differences belong in [Config] and in the config file it names.
//
// # Lifecycle
//
// A bad config file, a bad address or an error from the [Server] bean fails at
// construction. [ServerStarter.Run] starts the server after the readiness
// signal, and go-zero binds the listener there, not at construction.
// [ServerStarter.Stop] runs go-zero's process-wide shutdown phase.
//
// # Limits worth knowing
//
//   - One REST server per process. go-zero's shutdown phase, logx and the
//     metrics agent are process-wide, so the starter exposes one entry and no
//     instance level.
//   - A port conflict is found late, and as a process panic. The address is
//     not probed at construction; go-zero reports an address it cannot listen
//     on by panicking out of Start, which runs in the goroutine Run spawned.
//     Go-Spring's recover only wraps Run, so it cannot catch that panic: the
//     process exits with the panic instead of following Go-Spring's shutdown
//     path.
//   - Shutdown is process-wide. rest.Server has no per-server Stop; the
//     starter runs proc.Shutdown, the same phase go-zero's signal handler runs.
//   - A Server bean that returns NewInstance's result unchanged mounts no
//     route.
package StarterGoZeroREST
