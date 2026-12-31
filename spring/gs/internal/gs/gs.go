/*
 * Copyright 2024 The Go-Spring Authors.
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

//go:generate gs mock -o=gs_mock.go -i=ConditionContext,ArgContext

package gs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// BeanWireTag carries the container's bean decision trace, logged at Info
// level when [BeanWireLogEnabled] is on: the resolving phase logs which beans
// were dropped by conditions, the injecting phase logs, per injection point,
// who asked, the candidates, and which bean was selected. The phase start/end
// lines (wiring beans / wiring beans complete) always use this tag at Info
// regardless of the switch. A dedicated tag keeps the trace tunable (or routed
// to its own file) independently of log.TagAppDef.
var BeanWireTag = log.RegisterAppTag("bean_wire", "")

// BeanWireLogEnv is the environment variable that turns on the detailed bean
// decision trace. Truthy values (case-insensitive): "1", "true", "on", "yes".
// It is off by default so normal INFO startup logs show only the key steps;
// when set, the container logs the per-bean decisions at Info level under
// [BeanWireTag].
const BeanWireLogEnv = "GS_BEAN_WIRE_LOG"

// BeanWireLogEnabled reports whether the detailed bean decision trace is on.
func BeanWireLogEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(BeanWireLogEnv))) {
	case "1", "true", "on", "yes":
		return true
	default:
		return false
	}
}

// anyType is the [reflect.Type] of the [any] type.
var anyType = reflect.TypeFor[any]()

// As returns the [reflect.Type] of the given generic interface type T.
// It ensures that T is an interface type; otherwise, it panics.
func As[T any]() reflect.Type {
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Interface {
		panic("T must be interface")
	}
	return t
}

// BeanID uniquely identifies a bean in the IoC container by type and name.
type BeanID struct {
	Type reflect.Type // The bean's type
	Name string       // The bean's name
}

// BeanIDFor creates a BeanID for a specific type T.
// If a name is provided, it will be associated with the selector;
// otherwise, only the type is used to identify the bean.
func BeanIDFor[T any](name ...string) BeanID {
	if len(name) == 0 {
		return BeanID{Type: reflect.TypeFor[T]()}
	}
	return BeanID{Type: reflect.TypeFor[T](), Name: name[0]}
}

// String returns a human-readable string representation of the selector.
// Example: "{Type:*mypkg.MyBean,Name:myBeanInstance}"
func (s BeanID) String() string {
	var sb strings.Builder
	sb.WriteString("{")
	if s.Type != nil {
		sb.WriteString("Type:")
		if s.Type == anyType {
			sb.WriteString("any")
		} else {
			sb.WriteString(s.Type.String())
		}
	}
	if s.Name != "" {
		if sb.Len() > 1 {
			sb.WriteString(",")
		}
		sb.WriteString("Name:")
		sb.WriteString(s.Name)
	}
	sb.WriteString("}")
	return sb.String()
}

/************************************ cond ***********************************/

// ConditionBean represents a bean in the IoC container that can be queried by conditions.
type ConditionBean interface {
	GetName() string       // Returns the bean's name
	GetType() reflect.Type // Returns the bean's type
}

// ConditionContext provides access to the IoC container for conditions.
// Conditions can query properties or find beans in the container. Every
// method takes ctx, the context of the refresh the condition is evaluated
// in, so a method that logs has it at hand.
type ConditionContext interface {
	// Has checks if a property with the given key exists in the IoC container.
	// A key exists as a leaf value or as a prefix (map/slice node) of other keys.
	Has(ctx context.Context, key string) bool

	// Prop retrieves the leaf value stored under key; ok is false when key is
	// absent or exists only as a prefix of other keys. A caller that must tell
	// a missing key from a non-leaf node calls Prop and, on false, Has.
	Prop(ctx context.Context, key string) (string, bool)

	// Find searches for beans that match the given BeanSelector.
	// Returns an error if the search itself fails (e.g., container not ready).
	//
	// Error Constraint: the returned error must include detailed location
	// information (e.g., the BeanID being searched) so the caller can identify
	// which bean lookup caused the failure.
	Find(ctx context.Context, beanID BeanID) ([]ConditionBean, error)
}

// Condition defines a contract for conditional bean registration.
// A Condition can decide at runtime whether a particular bean should be registered.
type Condition interface {
	// Matches evaluates the condition against the given ConditionContext cc,
	// under ctx, the context of the refresh being resolved.
	// Returns true if the condition is satisfied.
	// Returns an error if the condition evaluation itself fails
	// (e.g., property not found, bean lookup error, expression parse failure).
	//
	// Error Constraint: the returned error must include the condition's identity
	// (e.g., condition type, property name, bean selector) and the underlying
	// cause so the caller can pinpoint which condition failed and why.
	Matches(ctx context.Context, cc ConditionContext) (bool, error)
}

/********************************* refresh ***********************************/

// RefreshState represents the lifecycle state of a container refresh. The
// container owns the state; the resolving and injecting phases are stateless.
type RefreshState int

const (
	RefreshDefault = RefreshState(iota) // Not refreshed yet.
	RefreshPrepare                      // Resolving is preparing (merging global beans and modules).
	Refreshing                          // Refresh is in progress.
	Refreshed                           // Refresh completed successfully.
)

/************************************* arg ***********************************/

// ArgContext provides the runtime context for resolving arguments.
// It allows checking conditions, binding properties, and wiring dependencies.
type ArgContext interface {
	// Check evaluates whether a given condition is satisfied.
	// Returns an error if the condition evaluation itself fails
	// (e.g., property not found, bean lookup error, expression parse failure).
	//
	// Error Constraint: the returned error must include the condition's identity
	// and the underlying cause so the caller can pinpoint which check failed.
	Check(ctx context.Context, c Condition) (bool, error)

	// Bind binds configuration or property values into the provided [reflect.Value].
	// Used for primitive types and structs with value tags.
	// Returns an error if binding fails (e.g., property missing, type mismatch,
	// value parse failure, struct tag syntax error).
	//
	// Error Constraint: the returned error must include the property key,
	// target type, and tag expression so the caller can locate the exact
	// binding that failed.
	Bind(ctx context.Context, v reflect.Value, tag string) error

	// Wire injects dependencies (beans) into the provided [reflect.Value].
	// Used for struct and interface type bean references.
	// Returns an error if wiring fails (e.g., bean not found, type not assignable,
	// circular dependency, multiple candidates without qualifier).
	//
	// Error Constraint: the returned error must include the target type, tag
	// expression, and candidate bean details so the caller can identify which
	// dependency injection failed.
	Wire(ctx context.Context, v reflect.Value, tag string) error
}

// Arg defines an interface for resolving arguments used in dependency injection.
// It determines how to obtain values for function or method parameters.
type Arg interface {
	// GetArgValue retrieves the argument value for the given type
	// using the provided ArgContext.
	// Returns an error if argument resolution fails (e.g., property missing,
	// bean not found, type not assignable, bind error, wire error).
	//
	// Error Constraint: the returned error must include the argument identity
	// (e.g., arg type, tag, index, or value) and the target type so the caller
	// can pinpoint which argument resolution failed and why.
	GetArgValue(ctx context.Context, a ArgContext, t reflect.Type) (reflect.Value, error)
}

/********************************* error ************************************/

// InjectionError wraps an injection failure with its bean context.
// It serves as a boundary marker: once an error is wrapped as InjectionError,
// recursive modules (arg, cond, etc.) should not add further context layers.
type InjectionError struct {
	Bean string   // Bean identifier, e.g. "myBean(/path/file.go:42)"
	Err  error    // The underlying error
	Path []string // Wiring path from the root to the bean, empty when unknown
}

// Error returns the formatted error message.
func (e *InjectionError) Error() string {
	s := fmt.Sprintf("cannot wire bean %s: %v", e.Bean, e.Err)
	if len(e.Path) > 0 {
		s += " (wiring path: " + strings.Join(e.Path, " -> ") + ")"
	}
	return s
}

// Unwrap returns the underlying error.
func (e *InjectionError) Unwrap() error {
	return e.Err
}

// WrapInjectErr wraps err with context.
// If err is already an InjectionError, it returns err unchanged
// to prevent duplicate wrapping.
//
// If bean is non-empty, it wraps as InjectionError with bean context.
// Otherwise, args[0] is used as format string for errutil.Explain
// with args[1:] as format arguments. If args[0] is not a string, the
// format context is skipped and err is returned as-is (still wrapped
// as InjectionError when bean is non-empty).
func WrapInjectErr(bean string, err error, args ...any) error {
	var e *InjectionError
	if !errors.As(err, &e) {
		if len(args) > 0 {
			if format, ok := args[0].(string); ok {
				err = errutil.Explain(err, format, args[1:]...)
			}
		}
		if bean == "" {
			return err
		}
		return &InjectionError{Bean: bean, Err: err}
	}
	return err
}
