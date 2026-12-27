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

package transaction

import (
	"context"
	"errors"
	"slices"
	"time"

	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// componentName is the instrumentation componentName name every meter and tracer in this
// package reports under.
const componentName = "go-spring.org/cloud/experimental/transaction"

// SagaCoordinator is the bundled in-process [Coordinator]: it runs a saga's
// steps synchronously and, on the first failure, compensates the already-
// succeeded steps in reverse order. It is a concrete type with open fields —
// set what an instance needs after [NewCoordinator] and export it as
// [Coordinator] at bean registration.
type SagaCoordinator struct {
	// Store is the saga-log [Store]. Without it the coordinator keeps no durable
	// log and a crash strands any in-flight saga; pass a durable Store in
	// production.
	Store Store

	// Prop is the process traffic convention used to stamp the traffic class on
	// the operation each step runs under.
	Prop traffic.Propagator

	// Metrics records the saga's terminal outcome; nil disables the metric.
	Metrics MetricsObserver
}

var _ Coordinator = (*SagaCoordinator)(nil)

// NewCoordinator returns a [SagaCoordinator] with the process defaults: the
// OTel-backed metrics observer and go-spring's standard traffic binding. With
// no Store it keeps no durable log, which is a valid transparent setup for
// tests and development.
func NewCoordinator() *SagaCoordinator {
	metrics, _ := NewMetricsOTelObserver()
	return &SagaCoordinator{Prop: traffic.NewDefaultPropagator(traffic.DefaultBinding()), Metrics: metrics}
}

// completedStep records a step that succeeded, so compensation can replay it in
// reverse with the exact value its Action produced.
type completedStep struct {
	step   Step
	result any
}

func (c *SagaCoordinator) Execute(ctx context.Context, s Saga) (Result, error) {
	res := Result{Status: StatusCommitted, StepResults: make(map[string]any, len(s.Steps))}
	completed := make([]completedStep, 0, len(s.Steps))

	for _, step := range s.Steps {
		// Record the intent before running: the Action may cause a side effect a
		// crash would strand, so a recovering process must know this step was in
		// flight and compensate it.
		c.persistRunning(ctx, s, completed, step.Name)

		result, err := c.runPhase(ctx, s.ID, step, PhaseAction, func(ctx context.Context) (any, error) {
			return step.Action(ctx)
		})
		if err != nil {
			// The failing action's error leads Result.Errors so a compensated
			// saga still explains why it rolled back.
			res.Errors = append(res.Errors, StepError{Step: step.Name, Phase: PhaseAction, Err: err})
			if result != nil {
				res.StepResults[step.Name] = result
			}
			c.compensate(ctx, s.ID, completed, &res)
			c.finish(ctx, s, &res, completed)
			return res, err
		}
		res.StepResults[step.Name] = result
		completed = append(completed, completedStep{step: step, result: result})
		// Confirm completion: fold this step into the log and clear the in-flight
		// marker, still StatusRunning until the saga terminates.
		c.persistRunning(ctx, s, completed, "")
	}

	c.finish(ctx, s, &res, completed)
	return res, nil
}

// Recover resumes an interrupted saga by compensating everything it might have
// effected, in reverse order (backward recovery). It loads the saga log by
// s.ID; a missing log or an already-terminal one is a no-op, so recovery is
// idempotent. The in-flight step (if any) is compensated first with a nil
// result — its Action return value was never recorded — followed by the
// completed steps in reverse. s supplies the step definitions the log cannot.
func (c *SagaCoordinator) Recover(ctx context.Context, s Saga) (Result, error) {
	if c.Store == nil {
		return Result{}, errutil.Explain(nil, "transaction: Recover requires a Store")
	}

	snap, err := c.Store.Load(ctx, ModeSaga, s.ID)
	if err != nil {
		if errors.Is(err, ErrLogNotFound) {
			// Nothing persisted (committed sagas delete their log): nothing to do.
			return Result{Status: StatusCommitted}, nil
		}
		return Result{}, err
	}
	if Status(snap.Status) != StatusRunning {
		// Already reached a terminal outcome; report it without acting again.
		return Result{Status: Status(snap.Status)}, nil
	}

	byName := make(map[string]Step, len(s.Steps))
	for _, step := range s.Steps {
		byName[step.Name] = step
	}

	// Build the set to compensate, most-recent first: the in-flight step (result
	// unknown, so nil) then the completed steps in reverse execution order.
	var toCompensate []completedStep
	if snap.InProgress != "" {
		if step, ok := byName[snap.InProgress]; ok {
			toCompensate = append(toCompensate, completedStep{step: step, result: nil})
		}
	}
	for _, name := range slices.Backward(snap.Done) {
		if step, ok := byName[name]; ok {
			toCompensate = append(toCompensate, completedStep{step: step, result: snap.Results[name]})
		}
	}

	res := Result{Status: StatusRunning, StepResults: snap.Results}
	if res.StepResults == nil {
		res.StepResults = make(map[string]any)
	}
	c.compensateOrdered(ctx, s.ID, toCompensate, &res)

	// The completed set (in the log's forward order) is what finish persists as
	// the terminal snapshot.
	completed := make([]completedStep, 0, len(snap.Done))
	for _, name := range snap.Done {
		if step, ok := byName[name]; ok {
			completed = append(completed, completedStep{step: step, result: snap.Results[name]})
		}
	}
	c.finish(ctx, s, &res, completed)
	return res, nil
}

// compensate undoes the succeeded steps in reverse order, collecting every
// failure into res.Errors and downgrading the status when one occurs.
func (c *SagaCoordinator) compensate(ctx context.Context, sagaID string, completed []completedStep, res *Result) {
	ordered := make([]completedStep, 0, len(completed))
	for _, cs := range slices.Backward(completed) {
		ordered = append(ordered, cs)
	}
	c.compensateOrdered(ctx, sagaID, ordered, res)
}

// compensateOrdered compensates the steps in the order given (already
// most-recent-first), collecting every failure into res.Errors and downgrading
// the status. An irreversible step (nil Compensate) is a compensation failure.
func (c *SagaCoordinator) compensateOrdered(ctx context.Context, sagaID string, ordered []completedStep, res *Result) {
	res.Status = StatusCompensated
	for _, cs := range ordered {
		if cs.step.Compensate == nil {
			// An irreversible step reached during rollback leaves the system
			// inconsistent; surface it rather than silently skip.
			res.Status = StatusCompensationFailed
			res.Errors = append(res.Errors, StepError{
				Step:  cs.step.Name,
				Phase: PhaseCompensate,
				Err:   errutil.Explain(nil, "transaction: step %q is irreversible (no Compensate)", cs.step.Name),
			})
			continue
		}
		_, err := c.runPhase(ctx, sagaID, cs.step, PhaseCompensate, func(ctx context.Context) (any, error) {
			return nil, cs.step.Compensate(ctx, cs.result)
		})
		if err != nil {
			res.Status = StatusCompensationFailed
			res.Errors = append(res.Errors, StepError{Step: cs.step.Name, Phase: PhaseCompensate, Err: err})
		}
	}
}

// runPhase runs one step phase under its retry policy and its standard span.
// The span's end func always fires with the phase's final error so failures are
// visible in the trace.
func (c *SagaCoordinator) runPhase(ctx context.Context, sagaID string, step Step, phase Phase,
	fn func(context.Context) (any, error)) (any, error) {

	ctx, end := BeginSagaSpan(ctx, sagaID, step.Name, phase)

	var result any
	err := runWithPolicy(ctx, c.Prop, step.Retry, step.Name, func(ctx context.Context) error {
		var e error
		result, e = fn(ctx)
		return e
	})
	end(err)
	return result, err
}

// persistRunning writes the in-flight saga log while steps run, when a store is
// configured: Status is StatusRunning, completed holds the steps whose Actions
// succeeded and inProgress names the step currently running (empty between
// steps). A persistence error is intentionally swallowed here: the saga has
// already made progress and failing the whole operation on a log write would be
// worse than a gap in the log. Durable-store implementations should surface such
// problems through their own monitoring.
func (c *SagaCoordinator) persistRunning(ctx context.Context, s Saga, completed []completedStep, inProgress string) {
	if c.Store == nil {
		return
	}
	if len(completed) == 0 && inProgress != "" && s.Method == "" {
		log.Warn(ctx, log.TagAppDef, "transaction: saga has no Method; recovery will skip it",
			log.String("saga", s.ID))
	}
	_ = c.Store.Save(ctx, c.newLog(s, StatusRunning, completed, inProgress))
}

// finish writes the terminal saga log. A committed saga's log is deleted (the
// work is done and needs no recovery); a compensated or failed saga's log is
// kept so operators and recovery can inspect it. Every terminal state leaves a
// log line too — a saga's outcome is the key lifecycle event an operator
// greps for, and the span alone is not greppable text.
func (c *SagaCoordinator) finish(ctx context.Context, s Saga, res *Result, completed []completedStep) {
	if c.Metrics != nil {
		c.Metrics.Outcome(ctx, "saga", res.Status.String())
	}
	if res.Status == StatusCommitted {
		log.Info(ctx, log.TagAppDef, "transaction: saga committed",
			log.String("saga", s.ID),
			log.String("status", res.Status.String()),
			log.Int("steps", len(completed)))
	} else {
		log.Warn(ctx, log.TagAppDef, "transaction: saga did not commit",
			log.String("saga", s.ID),
			log.String("status", res.Status.String()),
			log.Int("steps", len(completed)))
	}
	if c.Store == nil {
		return
	}
	if res.Status == StatusCommitted {
		_ = c.Store.Delete(ctx, ModeSaga, s.ID)
		return
	}
	_ = c.Store.Save(ctx, c.newLog(s, res.Status, completed, ""))
}

func (c *SagaCoordinator) newLog(s Saga, status Status, completed []completedStep, inProgress string) Log {
	names := make([]string, len(completed))
	results := make(map[string]any, len(completed))
	for i, cs := range completed {
		names[i] = cs.step.Name
		results[cs.step.Name] = cs.result
	}
	return Log{
		ID:         s.ID,
		Mode:       ModeSaga,
		Method:     s.Method,
		Status:     int(status),
		Done:       names,
		InProgress: inProgress,
		Results:    results,
		UpdatedAt:  time.Now(),
	}
}

// runWithPolicy runs fn once when the policy is zero, or under the bundled
// resilience "default" executor (retry, per-attempt timeout, ...) otherwise. It
// reuses [resilience.TimeoutRetry] so Saga step retries and outbound resilience share
// one knob set instead of duplicating retry logic here; the step's node becomes the
// executor's policy retry node.
func runWithPolicy(ctx context.Context, prop traffic.Propagator, p Retry, resource string, fn func(context.Context) error) error {
	if p.IsZero() {
		return fn(ctx)
	}
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		return err
	}
	mgr, err := resilience.NewManager(factories)
	if err != nil {
		return err
	}
	if err := mgr.ApplyTimeoutRetry(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
		Service: resource,
		Rules: []resilience.TimeoutRetryRule{{
			ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			TimeoutRetry: resilience.TimeoutRetry{Retry: p},
		}},
	}}}); err != nil {
		return err
	}
	defer func() { _ = mgr.Close() }()
	exec := mgr.Wrap(resource, nil, resilience.TimeoutRetry{})
	op := chain.NewOperation(ctx, prop)
	op.Service = resource
	// Declaring a non-zero Retry on the step is the caller's statement that the
	// step may be repeated, so every business error is retry-eligible unless the
	// error itself opts out with Retryable() == false.
	_, err = chain.Run(ctx, exec, op, func(ctx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, fn(ctx)
	}, chain.RetryOn(func(err error) bool {
		var r resilience.Retryable
		return !errors.As(err, &r) || r.Retryable()
	}))
	return err
}
