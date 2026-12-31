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

// Package gs_cond provides a set of composable conditions used to control
// bean registration for Go-Spring framework.
//
// It defines various condition types such as:
//
//   - OnFunc:          Uses a custom function to evaluate a condition.
//   - OnProperty:      Matches based on the presence or value of a property.
//   - OnBean:          Matches if at least one bean exists for a given selector.
//   - OnMissingBean:   Matches if no beans exist for a given selector.
//   - OnSingleBean:    Matches if exactly one bean exists for a given selector.
//   - OnExpression:    Evaluates a boolean expression over referenced properties.
//   - Not / Or / And / None: Logical combinators for composing multiple conditions.
package gs_cond

import (
	"context"
	"fmt"
	"strings"

	"go-spring.org/spring/gs/internal/gs"
	"go-spring.org/stdlib/errutil"
)

/********************************* OnFunc ************************************/

// onFunc is an implementation of [gs.Condition] that wraps a user-defined function.
// This allows defining a custom condition that is evaluated at runtime
// based on the provided function.
type onFunc struct {
	fn    func(ctx context.Context, cc gs.ConditionContext) (bool, error)
	desc  string       // What the condition checks, printed by a diagnosis
	inner gs.Condition // The condition fn stands for, when there is one
}

// OnFunc creates a condition that evaluates using the provided custom function.
// desc says what the function checks; a wiring error prints it when the
// condition disables a bean, so it must name the rule, not the implementation.
func OnFunc(desc string, fn func(ctx context.Context, cc gs.ConditionContext) (bool, error)) gs.Condition {
	return OnFuncFor(desc, nil, fn)
}

// OnFuncFor is [OnFunc] for a function that stands in for another condition:
// inner is what fn evaluates, read for the properties it depends on.
func OnFuncFor(desc string, inner gs.Condition, fn func(ctx context.Context, cc gs.ConditionContext) (bool, error)) gs.Condition {
	if desc == "" {
		panic("condition description cannot be empty")
	}
	if fn == nil {
		panic("condition function cannot be nil")
	}
	return &onFunc{fn: fn, desc: desc, inner: inner}
}

// Matches executes the wrapped function to determine if the condition is satisfied.
func (c *onFunc) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {
	ok, err := c.fn(ctx, cc)
	if err != nil {
		return false, MatchErr(err, c)
	}
	return ok, nil
}

func (c *onFunc) String() string {
	return c.desc
}

/******************************* OnProperty **********************************/

// PropertyCondition defines a condition that is evaluated based on the value
// of a property in the application context. It provides methods to customize
// behavior for missing properties and specific property values.
type PropertyCondition interface {
	gs.Condition
	MatchIfMissing() PropertyCondition      // Match if the property is missing
	HavingValue(s string) PropertyCondition // Match if the property has a specific value
}

// onProperty implements [PropertyCondition], allowing conditions based on
// the existence and value of properties in the context.
type onProperty struct {
	name           string  // Property name to check
	matchIfMissing bool    // Whether to match when the property is missing
	havingValue    *string // Expected value or expression for comparison
}

// OnProperty creates a new condition that checks for the presence
// and/or value of a specified property.
func OnProperty(name string) PropertyCondition {
	return &onProperty{name: name}
}

// MatchIfMissing sets the condition to match if the property is missing.
func (c *onProperty) MatchIfMissing() PropertyCondition {
	c.matchIfMissing = true
	return c
}

// HavingValue sets the expected value or expression to match.
func (c *onProperty) HavingValue(s string) PropertyCondition {
	c.havingValue = &s
	return c
}

// Matches evaluates the condition based on the property's existence and value.
func (c *onProperty) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {

	if c.havingValue == nil {
		if cc.Has(ctx, c.name) {
			return true, nil
		}
		return c.matchIfMissing, nil
	}

	val, ok := cc.Prop(ctx, c.name)
	if !ok {
		if cc.Has(ctx, c.name) {
			err := errutil.Explain(nil, "property %s is not a leaf node", c.name)
			return false, MatchErr(err, c)
		}
		return c.matchIfMissing, nil
	}

	havingValue := *c.havingValue
	if !strings.HasPrefix(havingValue, "expr:") {
		return val == havingValue, nil
	}

	// Evaluate as an expression if prefixed with "expr:"
	ok, err := EvalExpr(havingValue[5:], val)
	if err != nil {
		return false, MatchErr(err, c)
	}
	return ok, nil
}

func (c *onProperty) String() string {
	var sb strings.Builder
	sb.WriteString("OnProperty(name=")
	sb.WriteString(c.name)
	if c.havingValue != nil {
		sb.WriteString(",havingValue=")
		sb.WriteString(*c.havingValue)
	}
	if c.matchIfMissing {
		sb.WriteString(",matchIfMissing")
	}
	sb.WriteString(")")
	return sb.String()
}

/********************************* OnBean ************************************/

// onBean represents a condition that checks for the existence of beans
// matching a specific selector in the application context.
type onBean struct {
	beanID gs.BeanID // Bean selector used to find matching beans
}

// OnBean creates a condition that evaluates to true if at least one bean
// matches the specified type and optional name.
func OnBean[T any](name ...string) gs.Condition {
	return &onBean{beanID: gs.BeanIDFor[T](name...)}
}

// OnBeanID creates a condition that evaluates to true if at least one
// bean matches the provided selector.
func OnBeanID(beanID gs.BeanID) gs.Condition {
	return &onBean{beanID: beanID}
}

// Matches checks if there is at least one matching bean in the context.
func (c *onBean) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {
	beans, err := cc.Find(ctx, c.beanID)
	if err != nil {
		return false, MatchErr(err, c)
	}
	return len(beans) > 0, nil
}

func (c *onBean) String() string {
	return fmt.Sprintf("OnBean(selector=%s)", c.beanID)
}

/***************************** OnMissingBean *********************************/

// onMissingBean represents a condition that evaluates to true if no bean
// matches the specified selector in the context.
type onMissingBean struct {
	beanID gs.BeanID // Bean selector for finding beans
}

// OnMissingBean creates a condition that evaluates to true if no bean
// matches the given type and optional name.
func OnMissingBean[T any](name ...string) gs.Condition {
	return &onMissingBean{beanID: gs.BeanIDFor[T](name...)}
}

// OnMissingBeanID creates a condition that evaluates to true if no bean
// matches the provided selector.
func OnMissingBeanID(beanID gs.BeanID) gs.Condition {
	return &onMissingBean{beanID: beanID}
}

// Matches returns true if no beans matching the selector are found.
func (c *onMissingBean) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {
	beans, err := cc.Find(ctx, c.beanID)
	if err != nil {
		return false, MatchErr(err, c)
	}
	return len(beans) == 0, nil
}

func (c *onMissingBean) String() string {
	return fmt.Sprintf("OnMissingBean(selector=%s)", c.beanID)
}

/***************************** OnSingleBean **********************************/

// onSingleBean represents a condition that checks if exactly one bean
// matches the specified selector in the context.
type onSingleBean struct {
	beanID gs.BeanID // Bean selector for finding beans
}

// OnSingleBean creates a condition that evaluates to true if exactly one bean
// matches the given type and optional name.
func OnSingleBean[T any](name ...string) gs.Condition {
	return &onSingleBean{beanID: gs.BeanIDFor[T](name...)}
}

// OnSingleBeanID creates a condition that evaluates to true if exactly
// one bean matches the provided selector.
func OnSingleBeanID(beanID gs.BeanID) gs.Condition {
	return &onSingleBean{beanID: beanID}
}

// Matches returns true if exactly one bean matching the selector is found.
func (c *onSingleBean) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {
	beans, err := cc.Find(ctx, c.beanID)
	if err != nil {
		return false, MatchErr(err, c)
	}
	return len(beans) == 1, nil
}

func (c *onSingleBean) String() string {
	return fmt.Sprintf("OnSingleBean(selector=%s)", c.beanID)
}

/***************************** OnExpression **********************************/

// onExpression evaluates a boolean expression over properties referenced as
// ${name}. Each reference becomes a string variable in the evaluation
// environment, so values stay data rather than being spliced into the source.
type onExpression struct {
	expression string
}

// OnExpression creates a condition that evaluates a boolean expression.
func OnExpression(expression string) gs.Condition {
	return &onExpression{expression: expression}
}

// Matches resolves and evaluates the expression against the condition context.
func (c *onExpression) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {
	input, values, err := resolveExpression(ctx, c.expression, cc)
	if err != nil {
		return false, MatchErr(err, c)
	}
	ok, err := evalExpression(input, values, "")
	if err != nil {
		return false, MatchErr(err, c)
	}
	return ok, nil
}

func (c *onExpression) String() string {
	return fmt.Sprintf("OnExpression(expression=%s)", c.expression)
}

// resolveExpression replaces ${name} references outside string literals with
// generated variables and returns the values to bind for them.
func resolveExpression(ctx context.Context, expression string, cc gs.ConditionContext) (string, map[string]any, error) {
	var b strings.Builder
	values := map[string]any{}
	names := map[string]string{}
	var quote byte
	escaped := false
	for i := 0; i < len(expression); {
		ch := expression[i]
		if quote != 0 {
			b.WriteByte(ch)
			if quote == '`' {
				if ch == '`' {
					quote = 0
				}
			} else if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			quote = ch
			b.WriteByte(ch)
			i++
			continue
		}
		if ch != '$' || i+1 >= len(expression) || expression[i+1] != '{' {
			b.WriteByte(ch)
			i++
			continue
		}
		end := strings.IndexByte(expression[i+2:], '}')
		if end < 0 {
			return "", nil, errutil.Explain(nil, "expression %q has an unterminated property placeholder", expression)
		}
		name := strings.TrimSpace(expression[i+2 : i+2+end])
		if name == "" {
			return "", nil, errutil.Explain(nil, "expression %q has an empty property placeholder", expression)
		}
		varName, ok := names[name]
		if !ok {
			val, ok := cc.Prop(ctx, name)
			if !ok {
				if cc.Has(ctx, name) {
					return "", nil, errutil.Explain(nil, "property %s is not a leaf node", name)
				}
				return "", nil, errutil.Explain(nil, "property %q referenced by expression is missing", name)
			}
			varName = fmt.Sprintf("__gs_expr_prop_%d", len(values))
			names[name] = varName
			values[varName] = val
		}
		b.WriteString(varName)
		i += 2 + end + 1
	}
	return b.String(), values, nil
}

/********************************** Not ***************************************/

// onNot represents a condition that inverts the result of another condition.
type onNot struct {
	c gs.Condition // The condition to negate.
}

// Not creates a condition that returns the negation of another condition.
func Not(c gs.Condition) gs.Condition {
	if c == nil {
		panic("c cannot be nil")
	}
	return &onNot{c: c}
}

// Matches evaluates the wrapped condition and returns its negation.
func (c *onNot) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {
	ok, err := c.c.Matches(ctx, cc)
	if err != nil {
		return false, MatchErr(err, c)
	}
	return !ok, nil
}

func (c *onNot) String() string {
	return fmt.Sprintf("Not(%s)", c.c)
}

/********************************** Or ***************************************/

// onOr represents a condition that combines multiple conditions using
// a logical OR operator. It succeeds if at least one condition is satisfied.
type onOr struct {
	conditions []gs.Condition // List of conditions combined with OR
}

func checkConditions(conditions []gs.Condition) {
	for _, c := range conditions {
		if c == nil {
			panic("conditions cannot contain nil")
		}
	}
}

// Or combines multiple conditions using OR logic.
func Or(conditions ...gs.Condition) gs.Condition {
	checkConditions(conditions)
	return &onOr{conditions: conditions}
}

// Matches evaluates all conditions and returns true if at least one is satisfied.
func (g *onOr) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {
	for _, c := range g.conditions {
		if ok, err := c.Matches(ctx, cc); err != nil {
			return false, MatchErr(err, g)
		} else if ok {
			return true, nil
		}
	}
	return false, nil
}

func (g *onOr) String() string {
	return FormatGroup("Or", g.conditions)
}

/********************************* And ***************************************/

// onAnd represents a condition that combines multiple conditions using
// a logical AND operator. It succeeds only if all conditions are satisfied.
type onAnd struct {
	conditions []gs.Condition // List of conditions combined with AND
}

// And combines multiple conditions using AND logic.
func And(conditions ...gs.Condition) gs.Condition {
	checkConditions(conditions)
	return &onAnd{conditions: conditions}
}

// Matches evaluates all conditions and returns true only if all are satisfied.
func (g *onAnd) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {
	for _, c := range g.conditions {
		ok, err := c.Matches(ctx, cc)
		if err != nil {
			return false, MatchErr(err, g)
		} else if !ok {
			return false, nil
		}
	}
	return true, nil
}

func (g *onAnd) String() string {
	return FormatGroup("And", g.conditions)
}

/********************************** None *************************************/

// onNone represents a condition that succeeds only if none of the
// provided conditions are satisfied.
type onNone struct {
	conditions []gs.Condition // List of conditions combined with NONE
}

// None combines multiple conditions using NONE logic.
// Returns true only if all conditions are false.
func None(conditions ...gs.Condition) gs.Condition {
	checkConditions(conditions)
	return &onNone{conditions: conditions}
}

// Matches evaluates all conditions and returns true only if all are false.
func (g *onNone) Matches(ctx context.Context, cc gs.ConditionContext) (bool, error) {
	for _, c := range g.conditions {
		if ok, err := c.Matches(ctx, cc); err != nil {
			return false, MatchErr(err, g)
		} else if ok {
			return false, nil
		}
	}
	return true, nil
}

func (g *onNone) String() string {
	return FormatGroup("None", g.conditions)
}

/******************************* utilities ***********************************/

// MatchErr wraps a condition evaluation error with context identifying
// which condition failed and what the underlying error was.
func MatchErr(err error, c gs.Condition) error {
	return errutil.Explain(err, "condition %s matches error", c)
}

// PropertyValues renders the current value of every property condition inside
// c, c itself included, in the form `property "k" is "v"` or `property "k" is
// unset`. A compound condition (Not/Or/And/None) lists one entry per property
// condition it holds.
func PropertyValues(ctx context.Context, c gs.Condition, cc gs.ConditionContext) []string {
	var values []string
	var walk func(gs.Condition)
	walk = func(c gs.Condition) {
		switch x := c.(type) {
		case *onProperty:
			if v, ok := cc.Prop(ctx, x.name); ok {
				values = append(values, fmt.Sprintf("property %q is %q", x.name, v))
			} else {
				values = append(values, fmt.Sprintf("property %q is unset", x.name))
			}
		case *onFunc:
			walk(x.inner)
		case *onNot:
			walk(x.c)
		case *onOr:
			for _, sub := range x.conditions {
				walk(sub)
			}
		case *onAnd:
			for _, sub := range x.conditions {
				walk(sub)
			}
		case *onNone:
			for _, sub := range x.conditions {
				walk(sub)
			}
		}
	}
	walk(c)
	return values
}

// BeanSelector returns the selector that c looks up when c is, or wraps, an
// OnBean condition, and whether one was found. It walks the same wrappers as
// [PropertyValues] — an OnFuncFor's inner condition and the Not/Or/And/None
// combinators — so a bean disabled by a wrapped condition gets the same
// "no bean of type X" diagnosis as one disabled by a bare OnBean.
func BeanSelector(c gs.Condition) (gs.BeanID, bool) {
	switch x := c.(type) {
	case *onBean:
		return x.beanID, true
	case *onFunc:
		if x.inner != nil {
			return BeanSelector(x.inner)
		}
	case *onNot:
		return BeanSelector(x.c)
	case *onOr:
		for _, sub := range x.conditions {
			if id, ok := BeanSelector(sub); ok {
				return id, true
			}
		}
	case *onAnd:
		for _, sub := range x.conditions {
			if id, ok := BeanSelector(sub); ok {
				return id, true
			}
		}
	case *onNone:
		for _, sub := range x.conditions {
			if id, ok := BeanSelector(sub); ok {
				return id, true
			}
		}
	}
	return gs.BeanID{}, false
}

// FormatGroup formats a group of conditions (e.g., AND, OR, NONE) as a string
// for debugging and logging purposes.
func FormatGroup(op string, conditions []gs.Condition) string {
	var sb strings.Builder
	sb.WriteString(op)
	sb.WriteString("(")
	for i, c := range conditions {
		if i > 0 {
			sb.WriteString(",")
		}
		_, _ = fmt.Fprint(&sb, c)
	}
	sb.WriteString(")")
	return sb.String()
}
