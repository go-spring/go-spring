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

// Package gs_arg provides implementations for argument resolution and binding
// used by the Go-Spring framework.
//
// Key Features:
//   - Configuration property binding and dependency injection via struct tags.
//   - Precise positional binding through index-based arguments.
//   - Direct injection of fixed value arguments.
//   - Full support for variadic function parameters.
//   - Conditional execution with runtime evaluation.
package gs_arg

import (
	"context"
	"fmt"
	"reflect"

	"go-spring.org/spring/gs/internal/gs"
	"go-spring.org/spring/gs/internal/gs_lazy"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/typeutil"
)

// ArgErr wraps an argument resolution error with context identifying
// which argument failed and what the underlying error was.
func ArgErr(err error, arg gs.Arg) error {
	return gs.WrapInjectErr("", err, "arg %s get value error", arg)
}

// TagArg represents an argument resolved using a tag for property binding
// or dependency injection. An empty tag means "bind the whole configuration
// root" (${ROOT}) for property-binding targets.
type TagArg struct {
	Tag string
}

// Tag creates a TagArg with the given tag string. An empty tag binds the
// whole configuration root when used for property binding.
func Tag(tag string) gs.Arg {
	return TagArg{Tag: tag}
}

// GetArgValue resolves the tag to a value based on the target type.
// - For primitive types (int, string), it binds from configuration.
// - For structs/interfaces, it wires dependencies from the container.
// It returns an error if the type is neither bindable nor injectable.
func (arg TagArg) GetArgValue(ctx context.Context, a gs.ArgContext, t reflect.Type) (reflect.Value, error) {

	// A Lazy-typed parameter receives its slot: the addressable argument value
	// [Wire] fills with the handle and records for resolution after wiring. The
	// slot's cell is allocated here, before [reflect.Call] copies the value into
	// the constructor's parameter, so that copy shares it. This branch must win
	// over the property-binding one below, because a slot is a struct and would
	// otherwise be bound from configuration.
	if gs_lazy.IsLazy(t) {
		v := reflect.New(t).Elem()
		if err := a.Wire(ctx, v, arg.Tag); err != nil {
			return reflect.Value{}, ArgErr(err, arg)
		}
		return v, nil
	}

	// Bind property values based on the argument type.
	if typeutil.IsPropBindingTarget(t) {
		if arg.Tag == "" {
			arg.Tag = "${ROOT}"
		}
		v := reflect.New(t).Elem()
		if err := a.Bind(ctx, v, arg.Tag); err != nil {
			return reflect.Value{}, ArgErr(err, arg)
		}
		return v, nil
	}

	// Wire dependencies based on the argument type. A wiring error already
	// names the type and the tag, so it is returned as it is.
	if typeutil.IsBeanInjectionTarget(t) {
		v := reflect.New(t).Elem()
		if err := a.Wire(ctx, v, arg.Tag); err != nil {
			return reflect.Value{}, err
		}
		return v, nil
	}

	err := errutil.Explain(nil, "unsupported argument type %s", t.String())
	return reflect.Value{}, ArgErr(err, arg)
}

func (arg TagArg) String() string {
	return fmt.Sprintf("TagArg(tag=%s)", arg.Tag)
}

// IndexArg represents an argument that is bound by its explicit position
// (index) in the target function’s parameter list.
type IndexArg struct {
	Idx int    // The positional index (0-based).
	Arg gs.Arg // The wrapped argument value.
}

// Index creates an IndexArg with the given index and argument.
func Index(n int, arg gs.Arg) gs.Arg {
	return IndexArg{Idx: n, Arg: arg}
}

// GetArgValue for IndexArg should never be called directly.
// IndexArg is resolved by ArgList when assembling the function’s
// argument list. If called, it panics to indicate incorrect usage.
func (arg IndexArg) GetArgValue(ctx context.Context, a gs.ArgContext, t reflect.Type) (reflect.Value, error) {
	panic(errutil.ErrUnimplementedMethod)
}

func (arg IndexArg) String() string {
	return fmt.Sprintf("IndexArg(idx=%d)", arg.Idx)
}

// ContextArg represents an argument that injects the application's startup
// context into a constructor parameter. It is explicit at the gs.Provide call
// site because context.Context is not a bean and must not be injected
// implicitly.
type ContextArg struct{}

// Context creates a ContextArg with no configuration.
func Context() gs.Arg {
	return ContextArg{}
}

// GetArgValue returns the startup context passed to the container refresh when
// the target parameter can accept it as a context.Context.
func (arg ContextArg) GetArgValue(ctx context.Context, _ gs.ArgContext, t reflect.Type) (reflect.Value, error) {
	if ctx == nil {
		return reflect.Value{}, ArgErr(errutil.Explain(nil, "no application startup context"), arg)
	}
	v := reflect.ValueOf(ctx)
	if !v.Type().AssignableTo(t) {
		return reflect.Value{}, ArgErr(errutil.Explain(nil, "ContextArg cannot bind startup context to parameter type %s", t), arg)
	}
	return v, nil
}

func (arg ContextArg) String() string {
	return "ContextArg()"
}

// ValueArg represents a constant (fixed) value argument that does not need
// any resolution or injection.
type ValueArg struct {
	v any
}

// Value creates a ValueArg from a fixed constant value.
func Value(v any) gs.Arg {
	return ValueArg{v: v}
}

// checkAssignable checks whether v's type can be assigned to t.
// Returns v if assignable, otherwise returns an error.
func checkAssignable(v reflect.Value, t reflect.Type) (reflect.Value, error) {
	if !v.Type().AssignableTo(t) {
		err := errutil.Explain(nil, "cannot assign type %s to type %s", v.Type().String(), t.String())
		return reflect.Value{}, err
	}
	return v, nil
}

// GetArgValue returns the fixed value wrapped by ValueArg.
// If the value is nil, it returns the zero value of the target type.
// If the value’s type is not assignable to the target type, it returns an error.
func (arg ValueArg) GetArgValue(ctx context.Context, a gs.ArgContext, t reflect.Type) (reflect.Value, error) {
	if arg.v == nil {
		return reflect.Zero(t), nil
	}
	v := reflect.ValueOf(arg.v)
	val, err := checkAssignable(v, t)
	if err != nil {
		return reflect.Value{}, ArgErr(err, arg)
	}
	return val, nil
}

func (arg ValueArg) String() string {
	return fmt.Sprintf("ValueArg(val=%#v)", arg.v)
}

// ArgList manages a collection of arguments for a target function,
// including both fixed and variadic parameters.
//
// It supports two modes:
//   - Indexed mode: all arguments are provided with explicit positions (IndexArg).
//   - Sequential mode: arguments are provided in order (no explicit indices).
type ArgList struct {
	fnType reflect.Type // The reflected type of the target function.
	args   []gs.Arg     // The argument list (indexed or non-indexed).
}

// NewArgList validates and constructs an ArgList for the given function type.
//
// Validation checks:
//   - fnType must be a function type.
//   - Cannot mix indexed and non-indexed arguments.
//   - Index values must be within valid parameter bounds.
func NewArgList(fnType reflect.Type, args []gs.Arg) (*ArgList, error) {
	if fnType == nil {
		return nil, errutil.Explain(nil, "function type cannot be nil")
	}
	if fnType.Kind() != reflect.Func {
		return nil, errutil.Explain(nil, "expected function type, got %s", fnType.String())
	}

	// Determine number of fixed arguments.
	fixedArgCount := fnType.NumIn()
	if fnType.IsVariadic() {
		fixedArgCount--
	} else if len(args) > fixedArgCount {
		return nil, errutil.Explain(nil, "too many arguments: got %d, want at most %d for function %s", len(args), fixedArgCount, fnType.String())
	}

	// Initialize argument list with empty Tag() placeholders.
	fnArgs := make([]gs.Arg, fixedArgCount)
	for i := range fnArgs {
		fnArgs[i] = Tag("")
	}

	var (
		useIdx          bool
		notIdx          bool
		indexedFixedArg = make([]bool, fixedArgCount)
	)

	// Process each provided argument.
	for i := range args {
		switch arg := args[i].(type) {
		case IndexArg:
			useIdx = true
			if notIdx {
				return nil, errutil.Explain(nil, "arguments must be all indexed or non-indexed, found IndexArg at position %d after non-indexed arg", i)
			}
			if arg.Idx < 0 || arg.Idx >= fnType.NumIn() {
				return nil, errutil.Explain(nil, "invalid argument index %d, valid range [0, %d] for function %s", arg.Idx, fnType.NumIn()-1, fnType.String())
			}
			if arg.Idx < fixedArgCount {
				if indexedFixedArg[arg.Idx] {
					return nil, errutil.Explain(nil, "duplicate argument index %d in function %s", arg.Idx, fnType.String())
				}
				indexedFixedArg[arg.Idx] = true
				fnArgs[arg.Idx] = arg.Arg
			} else {
				fnArgs = append(fnArgs, arg.Arg)
			}
		default:
			notIdx = true
			if useIdx {
				return nil, errutil.Explain(nil, "arguments must be all indexed or non-indexed, found non-indexed arg at position %d after IndexArg", i)
			}
			if i < fixedArgCount {
				fnArgs[i] = arg
			} else {
				fnArgs = append(fnArgs, arg)
			}
		}
	}

	return &ArgList{fnType: fnType, args: fnArgs}, nil
}

// get resolves all arguments in the ArgList using the provided ArgContext.
// It returns a slice of reflect.Value ready for invocation of the target function.
func (r *ArgList) get(ctx context.Context, a gs.ArgContext) ([]reflect.Value, error) {

	fnType := r.fnType
	numIn := fnType.NumIn()
	variadic := fnType.IsVariadic()
	result := make([]reflect.Value, 0, len(r.args))

	// Processes each argument and converts it to a [reflect.Value].
	for idx, arg := range r.args {

		var t reflect.Type
		if variadic && idx >= numIn-1 {
			// For variadic parameters, use element type of the variadic slice.
			t = fnType.In(numIn - 1).Elem()
		} else {
			t = fnType.In(idx)
		}

		v, err := arg.GetArgValue(ctx, a, t)
		if err != nil {
			return nil, gs.WrapInjectErr("", err, "argument %d", idx)
		}
		if v.IsValid() {
			result = append(result, v)
		} else if !variadic || idx < numIn-1 {
			// Fixed parameters cannot be omitted: an argument whose
			// condition is not met contributes the zero value of its type.
			result = append(result, reflect.Zero(t))
		}
	}
	return result, nil
}

// Callable wraps a target function together with its resolved ArgList.
// It can be invoked at runtime with the correct arguments.
type Callable struct {
	fn      any
	argList *ArgList
}

// callableFuncType validates the type of a callable function.
// It returns the reflected type of the function if valid, or an error otherwise.
func callableFuncType(fn any) (reflect.Type, error) {
	if fn == nil {
		return nil, errutil.Explain(nil, "callable function cannot be nil")
	}
	fnValue := reflect.ValueOf(fn)
	fnType := fnValue.Type()
	if fnType.Kind() != reflect.Func {
		return nil, errutil.Explain(nil, "callable function must be a function type, got %s", fnType.String())
	}
	if fnValue.IsNil() {
		return nil, errutil.Explain(nil, "callable function value is nil")
	}
	return fnType, nil
}

// NewCallable creates a Callable by binding the given arguments to the function.
func NewCallable(fn any, args []gs.Arg) (*Callable, error) {
	fnType, err := callableFuncType(fn)
	if err != nil {
		return nil, err
	}
	argList, err := NewArgList(fnType, args)
	if err != nil {
		return nil, err
	}
	return &Callable{fn: fn, argList: argList}, nil
}

// Call resolves all arguments and invokes the underlying function.
func (r *Callable) Call(ctx context.Context, a gs.ArgContext) ([]reflect.Value, error) {
	ret, err := r.argList.get(ctx, a)
	if err != nil {
		return nil, err
	}
	return reflect.ValueOf(r.fn).Call(ret), nil
}

// BindArg represents a bound function ready to be executed conditionally.
type BindArg struct {
	r          *Callable      // Wrapped Callable
	fileline   string         // File:line info for debugging
	conditions []gs.Condition // Conditions for conditional execution
}

// validBindFunc validates that a function is a proper bind target.
// Valid signatures are func(...) T and func(...) (T, error).
func validBindFunc(fn any) error {
	t, err := callableFuncType(fn)
	if err != nil {
		return err
	}
	if numOut := t.NumOut(); numOut == 1 { // func(...) T
		if o := t.Out(0); !typeutil.IsErrorType(o) {
			return nil
		}
	} else if numOut == 2 { // func(...) (T, error)
		if o := t.Out(t.NumOut() - 1); typeutil.IsErrorType(o) {
			return nil
		}
	}
	err = errutil.Explain(nil, "expected func(...) T or func(...) (T, error), got %s", t.String())
	return errutil.Explain(err, "invalid bind function signature")
}

// Bind creates a BindArg for a given function and its arguments.
// The function must have a valid bindable signature.
func Bind(fn any, args ...gs.Arg) *BindArg {
	if err := validBindFunc(fn); err != nil {
		panic(err)
	}
	r, err := NewCallable(fn, args)
	if err != nil {
		panic(err)
	}
	return &BindArg{r: r}
}

// SetFileLine records the source location of the Bind() call.
func (arg *BindArg) SetFileLine(file string, line int) {
	arg.fileline = fmt.Sprintf("%s:%d", file, line)
}

// Condition appends runtime conditions that must be satisfied before execution.
func (arg *BindArg) Condition(conditions ...gs.Condition) *BindArg {
	for _, c := range conditions {
		if c == nil {
			panic("conditions cannot contain nil")
		}
	}
	arg.conditions = append(arg.conditions, conditions...)
	return arg
}

// GetArgValue executes the function if all conditions are met and returns the result.
// It returns an invalid [reflect.Value] if conditions are not met. It also propagates
// errors from the function or condition checks.
func (arg *BindArg) GetArgValue(ctx context.Context, a gs.ArgContext, t reflect.Type) (reflect.Value, error) {

	// Evaluate all conditions.
	for _, c := range arg.conditions {
		ok, err := a.Check(ctx, c)
		if err != nil {
			return reflect.Value{}, ArgErr(err, arg)
		} else if !ok {
			return reflect.Value{}, nil
		}
	}

	// Execute the function.
	out, err := arg.r.Call(ctx, a)
	if err != nil {
		return reflect.Value{}, ArgErr(err, arg)
	}
	if len(out) == 1 { // func(...) T
		v, err := checkAssignable(out[0], t)
		if err != nil {
			return reflect.Value{}, ArgErr(err, arg)
		}
		return v, nil
	}
	err, _ = out[1].Interface().(error)
	if err != nil {
		return reflect.Value{}, ArgErr(err, arg)
	}
	v, err := checkAssignable(out[0], t) // func(...) (T, error)
	if err != nil {
		return reflect.Value{}, ArgErr(err, arg)
	}
	return v, nil
}

func (arg *BindArg) String() string {
	return fmt.Sprintf("BindArg(fileline=%s)", arg.fileline)
}
