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

// adapter_run.go is the command-style client seam: [Run] threads one client
// operation through an [Executor], [AsSuccess] declares client-specific
// sentinel errors, and [IsRejection] identifies protection rejections.

package chain

import (
	"context"
	"errors"
)

// IsRejection reports whether err is one of the resilience protection rejects:
// rate-limited, circuit-open, bulkhead-full, or retry-budget-exceeded. Every
// client adapter checks these sentinels after an Execute to decide whether a
// rejection should be surfaced verbatim (rather than treated as the operation's
// own error), so the check is shared here rather than copy-pasted per starter.
func IsRejection(err error) bool {
	return errors.Is(err, ErrRateLimited) ||
		errors.Is(err, ErrCircuitOpen) ||
		errors.Is(err, ErrBulkheadFull) ||
		errors.Is(err, ErrRetryExceeded)
}

// RunOption adjusts how [Run] classifies a call's outcome.
type RunOption func(*options)

type options struct {
	// asSuccess answers whether a returned error should be accounted as
	// success ([AsSuccess] stacks here); the default accounts every error as
	// a fault.
	asSuccess func(error) bool
	// answerIf answers whether a returned error is a verdict about the
	// REQUEST rather than a fault of the endpoint ([AnswerIf] stamps here).
	answerIf func(error) bool
	// retryOn classifies a returned error as eligible for retry; the default
	// is [IsNetError] (see [newOptions]), and [RetryOn] only widens it.
	retryOn func(error) bool
}

// newOptions applies opts over the defaults.
//
// The retry classification defaults to [IsNetError]: a user who configures a
// retry policy has decided their calls may repeat, so the transport class —
// the calls that never landed — is what the policy retries without the
// adapter re-signing it. An adapter adds its driver's own transient families
// with [RetryOn]; retry itself still only happens when the policy (the
// governance config) enables it, so the default classifier alone retries
// nothing.
func newOptions(opts []RunOption) options {
	o := options{
		asSuccess: func(error) bool { return false },
		answerIf:  func(error) bool { return false },
		retryOn:   IsNetError,
	}
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// AsSuccess marks a sentinel error (matched with errors.Is) as a normal
// outcome rather than a fault. Such an error means the downstream answered
// the protocol correctly — a cache miss / "no rows" — so it must neither trip
// the breaker nor trigger a retry, while still being returned to the caller
// verbatim. Without this, a service with a low cache hit rate would count its
// misses as failures and trip the breaker against a healthy downstream.
//
// Which errors count as normal is client-specific, so each caller declares its
// own sentinels: redis.Nil, gorm.ErrRecordNotFound, memcache.ErrCacheMiss.
// Multiple AsSuccess options stack (OR). Use [AsSuccessIf] when the normal set
// is a PROPERTY of the error rather than a fixed value.
func AsSuccess(sentinel error) RunOption {
	return func(o *options) {
		prev := o.asSuccess
		o.asSuccess = func(e error) bool {
			return prev(e) || errors.Is(e, sentinel)
		}
	}
}

// AsSuccessIf is [AsSuccess] for a class of errors: pred answers whether err is
// a normal outcome. It exists because some clients express "the server answered
// definitively" as a family of values (an SMTP permanent failure, a Cypher
// client error) that no single sentinel matches.
//
// The contract is the same as [AsSuccess]: a matched error is returned verbatim
// but counts as neither a breaker failure nor a retry trigger. pred is only
// called for a non-nil error. Use [AnswerIf] instead when the outcome is an
// error for the caller (a rejected statement) rather than a normal result.
func AsSuccessIf(pred func(error) bool) RunOption {
	return func(o *options) {
		prev := o.asSuccess
		o.asSuccess = func(e error) bool {
			return prev(e) || pred(e)
		}
	}
}

// AnswerIf marks errors for which pred returns true as a VERDICT about the
// request rather than a fault of the endpoint: a protocol rejection, a
// client-side query error, a request the client refused to send. The matched
// error is stamped with [AnswerError] and returned to the caller (and left in
// the round) as the error it is, while the health layers — endpoint suspension
// and the circuit breaker — read it as no evidence against the downstream.
//
// The difference from [AsSuccessIf] is what the outcome IS, not how it is
// accounted: a cache miss / "no rows" is a normal result and belongs to
// AsSuccess; a syntax error the peer replied with is still an error for the
// caller, and keeping it visible is the point of this option.
//
// Like [AsSuccess], this is not a retry class: a matched error is retried only
// if it also carries a retry classification, which a verdict is not expected
// to.
func AnswerIf(pred func(error) bool) RunOption {
	return func(o *options) {
		prev := o.answerIf
		o.answerIf = func(e error) bool {
			return prev(e) || pred(e)
		}
	}
}

// RetryOn marks errors for which pred returns true as eligible for retry.
//
// Retry is a WHITELIST over the transport base: an unclassified failure is
// not known to be transient, so outside [IsNetError] (the default class) and
// the classes this option adds, nothing is retried. This option is how a
// client declares its own transient class — the errors of a third-party
// library cannot declare themselves retryable. Multiple RetryOn options
// stack (OR) over the default, and a [AsSuccess]/[AsSuccessIf] match wins: a
// tolerated error is a normal outcome and is never retried. Classification
// alone retries nothing: the retry must also be enabled by the policy the
// governance config resolves for this call.
//
// The caller-visible error is unchanged: the retry decision is carried by an
// internal wrapper handed to the executor only, and [Run] still returns the
// original error.
func RetryOn(pred func(error) bool) RunOption {
	return func(o *options) {
		prev := o.retryOn
		o.retryOn = func(e error) bool {
			return (prev != nil && prev(e)) || pred(e)
		}
	}
}

// retryableError carries "this failure is transient" to the executor's retry
// loop without altering what the caller receives: [Run] returns the original
// error, never this wrapper.
type retryableError struct{ err error }

func (e retryableError) Error() string   { return e.err.Error() }
func (e retryableError) Unwrap() error   { return e.err }
func (e retryableError) Retryable() bool { return true }

// Run executes fn under exec for the call described by call. Protection is
// scoped to the service exec was built for, but call must still STATE that
// service ([Operation.Service]): layers above exec — the fault layer
// among them — read the operation, not the executor, and a call that names no
// service matches only the rules that name none.
// It is the single "run one client operation through the resilience executor"
// body that every client adapter (redis.Hook, gorm callback, connection wrapper,
// http.RoundTripper, ...) otherwise copy-pastes, extracted so the nil-as-success
// and rejection/fault translation semantics live in exactly one place.
//
// A returned error matched by a [AsSuccess] option (a cache miss / "no rows")
// is treated as success for resilience purposes — it does not count toward
// the breaker or trigger a retry — yet is still returned to the caller
// verbatim, so the caller's errors.Is checks keep working. Clients with no
// such sentinel pass no option.
//
// A returned error matched by a [RetryOn] option is presented to the executor
// as retry-eligible: the label's configured schedule decides whether another
// attempt runs. The caller still receives the original error, never the
// internal marker. A [AsSuccess] match wins (a normal outcome is never retried).
//
// The return is the operation's own value (a command reply, a fetched item, ...)
// plus the error to propagate. Callers whose operation yields nothing pass
// struct{}{} for T and discard the result. Semantics:
//
//   - A resilience rejection ([ErrRateLimited] / [ErrCircuitOpen] /
//     [chain.ErrBulkheadFull]) is returned verbatim.
//   - On a normal downstream failure, the returned error is fn's own error.
//   - When a fault injector short-circuited the attempt before fn ran (fn's
//     error is nil but the executor still returns an injected error), the
//     injected error is preferred so it is not silently swallowed as success.
func Run[T any](ctx context.Context, exec Executor, call Operation,
	fn func(context.Context, Peer) (T, error), opts ...RunOption) (T, error) {

	o := newOptions(opts)
	asSuccess, answerIf, retryOn := o.asSuccess, o.answerIf, o.retryOn

	var result T
	if exec == nil {
		return fn(ctx, Peer{})
	}
	var callErr error
	execErr := exec.Execute(ctx, call, new(Recorder), func(attemptCtx context.Context, rd *Round) error {
		var peer Peer // the round's routing handoff; zero when no round ran
		if rd != nil {
			peer = rd.Peer
		}
		result, callErr = fn(attemptCtx, peer)
		// A verdict about the request — the peer's definitive answer, or a
		// request the client rejected as invalid — is stamped before the
		// success check, so every consumer sees the same fact: the error stays
		// the caller's, and the health layers read it as no evidence.
		if callErr != nil && answerIf(callErr) && !IsAnswerError(callErr) {
			callErr = AnswerError(callErr)
		}
		if callErr == nil || asSuccess(callErr) {
			return nil // success or a tolerated sentinel (cache miss / "no rows")
		}
		if retryOn != nil && retryOn(callErr) {
			// The executor sees a retry-eligible error; the caller still gets
			// callErr verbatim (see Run's return below).
			return retryableError{callErr}
		}
		return callErr // a real failure feeds the breaker
	})
	if execErr != nil {
		if IsRejection(execErr) {
			return result, execErr // rejected before (or around) the call
		}
		// On the normal failure path execErr equals callErr (the closure returned
		// it). They diverge only when the closure never ran — e.g. a fault injector
		// short-circuited the attempt before reaching fn, leaving callErr nil
		// while the executor still returns the injected error. Prefer execErr so
		// the failure is not silently swallowed as success.
		if callErr == nil {
			return result, execErr
		}
		return result, callErr
	}
	return result, callErr
}
