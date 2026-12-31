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

package scheduling

import (
	"context"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

func init() {
	// The package's default [Observer] bean: an application that contributes
	// its own Observer takes precedence. A job built without one uses the
	// process default; [WithObserver] overrides it per execution.
	gs.Provide(NewOTelObserver).Name("scheduling.observer").Condition(gs.OnMissingBean[Observer]())

	// [Server] is registered under a distinct name so it coexists with any
	// HTTP/RPC server the app also runs. Enabled by default, but only active
	// once at least one [Job] bean is present — an app that imports the
	// package without registering jobs pays nothing.
	gs.Provide(&Server{}).
		Name("schedulerServer").
		Condition(gs.OnProperty("spring.scheduler.enabled").HavingValue("true").MatchIfMissing()).
		Condition(gs.OnBean[*Job]()).
		As[gs.Server]()
}

// Server drives the [Job] beans as a gs.Server that opens no port: jobs start
// firing once the application is ready and, on SIGTERM, Stop drains the
// in-flight runs before the process exits. Its exported fields are populated
// by the IoC container.
//
// A job is a bean of the concrete type [Job] (no interface: nothing can
// implement it by accident, and navigation lands on the struct), built by
// [NewJob] in the work's constructor — typically from a bound method of your
// own struct, so the job's dependencies are resolved by the container. The
// schedule is declared there too, next to the work it describes:
//
//	func NewCleanupJob(db *gormcore.DB) *Job {
//	    svc := &CleanupService{db: db}
//	    return scheduling.NewJob("cleanup", FixedRate(5*time.Minute), svc.Cleanup)
//	}
//
//	gs.Provide(NewCleanupJob)
//
// Multi-replica de-duplication attaches a lock to the Job with [WithLock]
// taking the injected lock.Locker bean directly; only the replica that wins
// the lock runs the fire. The shutdown drain is bounded by the orchestrator's
// kill deadline, not a config value. A job's cadence is part of what the job
// is, so it is not something an operator retunes from a config file — for
// ops-managed schedules use a job platform (e.g. starter-xxljob) instead.
type Server struct {
	// Jobs are all [Job] beans — the units of work the application registered,
	// each carrying its own schedule, options and lock.
	Jobs []*Job `autowire:"?"`

	// Observer is the per-fire metric seam; the container injects the default
	// when the application contributes none.
	Observer Observer `autowire:""`

	sched *Scheduler
}

// Run wires the configured jobs, then blocks until the application shuts down.
// It validates and builds every task before signalling readiness, so a
// misconfiguration (unknown job, bad cron, missing locker) fails startup rather
// than surfacing on a later fire. Scheduling begins only after the application
// is ready, so jobs never race application startup.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	log.Debug(ctx, log.TagAppDef, "scheduler starting", func() []log.Field {
		return []log.Field{log.Int("jobs", len(s.Jobs))}
	})

	s.sched = NewScheduler(s.Observer)
	if err := s.build(); err != nil {
		return err
	}

	<-sig.TriggerAndWait()

	if err := s.sched.Start(ctx); err != nil {
		return err
	}
	log.Info(ctx, log.TagAppDef, "scheduler started", log.Int("jobs", len(s.Jobs)))

	<-ctx.Done()
	return nil
}

// Stop halts scheduling and drains in-flight runs. It is called during
// graceful shutdown with the framework's shutdown context; the drain is
// bounded by whatever that context carries — in production the orchestrator
// (K8s terminationGracePeriod, systemd TimeoutStopSec) is the real deadline
// and force-kills the process past it, so no second knob is added here.
func (s *Server) Stop(ctx context.Context) error {
	if s.sched == nil {
		return nil
	}
	if err := s.sched.Stop(ctx); err != nil {
		log.Warn(ctx, log.TagAppDef, "scheduler drain timed out", log.Err(err))
		return err
	}
	return nil
}

// build turns the registered Job beans into scheduled tasks. Each Job was
// validated by [NewJob] at construction; what remains here is only what a job
// cannot know about itself: that its name is unique on this scheduler. A job's
// lock references a locker it already holds (bridged by [WithLock] at
// construction), so there is nothing left to resolve.
func (s *Server) build() error {
	for _, j := range s.Jobs {
		if _, err := s.sched.Schedule(j); err != nil {
			return errutil.Explain(err, "scheduler: failed to schedule job %q", j.Name())
		}
	}
	return nil
}
