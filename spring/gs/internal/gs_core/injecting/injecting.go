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

package injecting

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs/internal/gs"
	"go-spring.org/spring/gs/internal/gs_bean"
	"go-spring.org/spring/gs/internal/gs_cond"
	"go-spring.org/spring/gs/internal/gs_dync"
	"go-spring.org/spring/gs/internal/gs_lazy"
	"go-spring.org/spring/gs/internal/gs_util"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/patchutil"
	"go-spring.org/stdlib/typeutil"
)

// Injecting is the core IoC container component.
// It handles bean creation, dependency injection, lifecycle management,
// dynamic property updates, and destroy callbacks.
type Injecting struct {
	props       *gs_dync.Properties     // dynamic property provider
	destroyers  []func()                // destroy callbacks, in reverse dependency order
	preStoppers []func(context.Context) // PreStop callbacks, in reverse dependency order
}

// New creates a new Injecting instance.
func New(p flatten.Storage) *Injecting {
	return &Injecting{
		props: gs_dync.New(p),
	}
}

// DynamicObjectsCount returns the number of objects that can be dynamically refreshed.
func (c *Injecting) DynamicObjectsCount() int {
	if c.props == nil {
		return 0
	}
	return c.props.ObjectsCount()
}

// RefreshProperties updates the dynamic properties in the container. It is a
// no-op when no gs.Dync values were registered (c.props is nil), since there
// is nothing dynamic to propagate.
func (c *Injecting) RefreshProperties(ctx context.Context, p flatten.Storage) error {
	if c.props == nil {
		return nil
	}
	if err := c.props.Refresh(ctx, p); err != nil {
		return errutil.Explain(err, "refresh dynamic properties failed")
	}
	return nil
}

// Refresh wires all provided beans and prepares them for use.
// It performs the following operations:
//
//  1. Builds indexes for bean lookup by name and type.
//  2. Wires all root beans (entry points of the dependency graph), recursively wiring dependencies.
//  3. Resolves Lazy-typed slots (deferred dependencies) recorded during wiring.
//  4. Collects the shutdown callbacks for beans in dependency-safe order:
//     the PreStops the app runs before any server stops, the destroyers the
//     container runs after.
//  5. Cleans up metadata.
//
// beans holds every registered definition; the ones a condition dropped are
// indexed apart, only to explain a missing dependency.
//
// Behavior is influenced by properties:
// - spring.force-autowire-is-nullable: whether missing dependencies are treated as nullable.
func (c *Injecting) Refresh(roots, beans []*gs_bean.BeanDefinition) (err error) {
	return c.run(roots, beans, false)
}

// Validate checks the wiring graph the same way [Refresh] does — indexes,
// dependencies, constructor arguments, field tags and configuration binding —
// without invoking a constructor, an Init callback, or any destroyer.
func (c *Injecting) Validate(roots, beans []*gs_bean.BeanDefinition) error {
	return c.run(roots, beans, true)
}

func (c *Injecting) run(roots, beans []*gs_bean.BeanDefinition, validate bool) (err error) {
	log.Info(context.Background(), gs.BeanWireTag, "wiring beans",
		log.Bool("validate", validate), log.Int("root_beans", len(roots)), log.Int("total_beans", len(beans)))

	var forceAutowireIsNullable bool
	{
		s, _ := c.props.Data().Value("spring.force-autowire-is-nullable")
		forceAutowireIsNullable, _ = strconv.ParseBool(s)
	}

	// Step 1: Build bean indexes for lookup by name and type.
	beansByName := make(map[string][]*gs_bean.BeanDefinition)
	beansByType := make(map[reflect.Type][]*gs_bean.BeanDefinition)
	deletedByType := make(map[reflect.Type][]*gs_bean.BeanDefinition)
	for _, b := range beans {
		if b.GetStatus() == gs_bean.StatusDeleted {
			deletedByType[b.GetType()] = append(deletedByType[b.GetType()], b)
			for _, t := range b.GetExports() {
				deletedByType[t] = append(deletedByType[t], b)
			}
			continue
		}
		beansByName[b.GetName()] = append(beansByName[b.GetName()], b)
		beansByType[b.GetType()] = append(beansByType[b.GetType()], b)
		for _, t := range b.GetExports() { // Register additional exported types
			beansByType[t] = append(beansByType[t], b)
		}
	}
	log.Trace(context.Background(), gs.BeanWireTag, "built bean indexes", func() []log.Field {
		return []log.Field{log.Int("by_name", len(beansByName)), log.Int("by_type", len(beansByType))}
	})

	stack := NewStack()
	defer func() {
		// The wiring path at the point of failure (captured in wireBean before
		// the stack unwound) travels inside the error, so the one line the
		// caller prints shows both the bean that failed and what pulled it in.
		if err != nil {
			var e *gs.InjectionError
			if errors.As(err, &e) && len(e.Path) == 0 {
				e.Path = stack.failedPath
			}
		}
	}()

	r := &Injector{
		props:                   c.props,
		beansByName:             beansByName,
		beansByType:             beansByType,
		deletedByType:           deletedByType,
		forceAutowireIsNullable: forceAutowireIsNullable,
		validate:                validate,
	}

	// Step 2: Wire all root beans. Validation additionally walks every active
	// bean, because a registered bean is a declared part of the graph even when
	// nothing reachable from a root pulls it.
	for _, b := range roots {
		if err = r.wireBean(b, stack); err != nil {
			return err
		}
	}
	if validate {
		for _, b := range beans {
			if b.GetStatus() == gs_bean.StatusDeleted {
				continue
			}
			if err = r.wireBean(b, stack); err != nil {
				return err
			}
		}
	}

	// Step 3: Fill the Lazy-typed slots recorded during wiring. It still runs
	// during wiring so a slot can construct the bean it names, even one
	// nothing else pulled; a nullable slot with no bean gets the zero value.
	// Resolution can record further slots, so len is re-read every iteration on
	// purpose — a range would snapshot the slice and miss them. Hard (non-Lazy)
	// cycles still fail in wireBean.
	var b *gs_bean.BeanDefinition
	for i := 0; i < len(stack.lazyRefs); i++ {
		ref := stack.lazyRefs[i]
		if b, err = r.getBean(ref.value.Type(), ref.tag, ref.owner, stack); err != nil {
			return gs.WrapInjectErr(ref.owner, err, "lazy dependency in %s cannot be resolved", ref.at)
		}
		if b == nil {
			ref.value.Set(reflect.Zero(ref.value.Type()))
			continue
		}
		ref.value.Set(b.GetValue())
	}

	// Step 4: Collect the shutdown callbacks in dependency-safe order.
	// Validation never runs them, so it does not need the lists.
	if !validate {
		c.destroyers, c.preStoppers, err = stack.getSortedShutdownCallbacks()
		if err != nil {
			return err
		}
	}

	// Step 5: Clean up metadata.
	if c.props.ObjectsCount() == 0 {
		c.props = nil
	}
	log.Info(context.Background(), gs.BeanWireTag, "wiring beans complete",
		log.Int("beans_wired", len(stack.beanDepMap)),
		log.Int("destroyers", len(c.destroyers)),
		log.Int("pre_stoppers", len(c.preStoppers)),
	)
	return nil
}

// PreStoppers returns the PreStop callbacks collected at wiring time, in
// reverse dependency order over the wired beans.
func (c *Injecting) PreStoppers() []func(context.Context) {
	return c.preStoppers
}

// Close shuts down the container by invoking all registered destroyer callbacks.
// The destroyers are executed in reverse order respecting dependency relationships,
// ensuring that beans are destroyed after the beans they depend on.
// Any errors returned from destroy methods are logged but do not stop the shutdown process.
func (c *Injecting) Close() {
	log.Debug(context.Background(), log.TagAppDef, "container closing", func() []log.Field {
		return []log.Field{log.Int("destroyers", len(c.destroyers))}
	})
	for _, f := range c.destroyers {
		f()
	}
}

// Injector performs core dependency injection and bean lifecycle management.
// Responsibilities include:
// - Constructor invocation and creation of bean values.
// - Field injection and wiring of struct dependencies.
// - Initialization callbacks execution.
// - Bean status management (creating, created, wired).
// - Lazy field handling and circular dependency detection.
// - Respecting forceAutowireIsNullable flag to treat missing dependencies as optional.
type Injector struct {
	props                   *gs_dync.Properties                        // Property resolver
	beansByName             map[string][]*gs_bean.BeanDefinition       // Beans indexed by name
	beansByType             map[reflect.Type][]*gs_bean.BeanDefinition // Beans indexed by type
	deletedByType           map[reflect.Type][]*gs_bean.BeanDefinition // Beans dropped by a condition, indexed by type
	forceAutowireIsNullable bool                                       // Treat missing references as nullable
	validate                bool                                       // Resolve the graph without constructing beans
}

// findBeans retrieves all beans matching the specified BeanID.
// Matching is done first by type (if Type is not nil), then filtered by Name (if Name is not empty).
// Returns a slice of BeanDefinition; may be empty if no match is found.
func (c *Injector) findBeans(beanID gs.BeanID) []*gs_bean.BeanDefinition {
	var beans []*gs_bean.BeanDefinition
	if beanID.Type != nil {
		beans = c.beansByType[beanID.Type]
	}
	if beanID.Name != "" {
		var ret []*gs_bean.BeanDefinition
		for _, b := range beans {
			if beanID.Name == b.GetName() {
				ret = append(ret, b)
			}
		}
		beans = ret
	}
	log.Trace(context.Background(), gs.BeanWireTag, "find beans", func() []log.Field {
		return []log.Field{log.Any("bean_id", beanID), log.Int("found", len(beans))}
	})
	return beans
}

// beanIDString renders a DependsOn id: the name when set, else the type.
func beanIDString(s gs.BeanID) string {
	if s.Name != "" {
		return s.Name
	}
	return s.Type.String()
}

// beanNames returns the display names of beans, in order.
func beanNames(beans []*gs_bean.BeanDefinition) []string {
	names := make([]string, len(beans))
	for i, b := range beans {
		names[i] = b.String()
	}
	return names
}

// WireTag represents the parsed structure of an injection tag.
// Format: "BeanName?" where "?" marks the dependency as nullable.
type WireTag struct {
	beanName string // The target bean's name
	nullable bool   // Whether the injection can be nil
}

// String converts a WireTag back to its string representation.
func (tag WireTag) String() string {
	var sb strings.Builder
	sb.WriteString(tag.beanName)
	if tag.nullable {
		sb.WriteString("?")
	}
	return sb.String()
}

// parseWireTag parses a raw wire tag string into a structured WireTag.
func parseWireTag(str string) (tag WireTag) {
	if str != "" {
		if n := len(str) - 1; str[n] == '?' {
			tag.beanName = str[:n]
			tag.nullable = true
		} else {
			tag.beanName = str
		}
	}
	return
}

// toWireString converts a slice of WireTags into a comma-separated string.
func toWireString(tags []WireTag) string {
	var buf bytes.Buffer
	for i, tag := range tags {
		buf.WriteString(tag.String())
		if i < len(tags)-1 {
			buf.WriteByte(',')
		}
	}
	return buf.String()
}

// explainMissing says why no active bean matches the type and the name: it
// states each cause, then what to do about it. The causes are the bean was
// never registered, a condition disabled it, the name is not one of the
// registered names, or the bean with that name does not export the type.
func (c *Injector) explainMissing(t reflect.Type, name string, stack *Stack) string {
	var causes, fixes []string

	named := c.beansByName[name]
	exports := false
	for _, b := range named {
		if b.GetType() == t || slices.Contains(b.GetExports(), t) {
			exports = true
		}
	}
	deleted := c.deletedByType[t]

	switch {
	case len(named) > 0 && !exports:
		var types []string
		for _, b := range named {
			types = append(types, b.GetType().String())
		}
		causes = append(causes, fmt.Sprintf("the bean %q (%s) is registered but does not export %s",
			name, strings.Join(types, ", "), t))
		fixes = append(fixes, fmt.Sprintf("add .As[%s]() to its definition", t))
	case name != "" && len(c.beansByType[t]) > 0:
		var names []string
		for _, b := range c.beansByType[t] {
			names = append(names, b.GetName())
		}
		causes = append(causes, fmt.Sprintf("no bean named %q of type %s is registered, the beans of this type are named [%s]",
			name, t, strings.Join(names, ", ")))
		fixes = append(fixes, "use one of those names in the tag")
	case len(named) == 0 && len(c.beansByType[t]) == 0 && len(deleted) == 0:
		if name != "" {
			causes = append(causes, fmt.Sprintf("no bean named %q of type %s is registered", name, t))
		} else {
			causes = append(causes, fmt.Sprintf("no bean of type %s is registered", t))
		}
		fixes = append(fixes, fmt.Sprintf("register one with gs.Provide, or make this injection optional with the \"?\" tag"))
	}

	for _, b := range deleted {
		s := fmt.Sprintf("the bean %s of type %s is registered but disabled by condition %s", b.String(), t, b.GetRejectedBy())
		if values := gs_cond.PropertyValues(b.GetRejectedBy(), NewArgContext(c, stack)); len(values) > 0 {
			s += ", " + strings.Join(values, ", ")
		}
		// An OnBean condition fails because its selector finds nothing: say so,
		// which is the next link in the chain of "why is this bean missing".
		if id, ok := gs_cond.BeanSelector(b.GetRejectedBy()); ok && len(c.findBeans(id)) == 0 {
			s += fmt.Sprintf(", and no bean of type %s is registered", id.Type)
		}
		causes = append(causes, s)
		if len(fixes) == 0 {
			fixes = append(fixes, "satisfy the condition, or make this injection optional with the \"?\" tag")
		}
	}
	return strings.Join(append(causes, fixes...), "; ")
}

// explainAmbiguous builds the error for several beans answering one single-bean
// injection point; the container never picks one on its own.
func explainAmbiguous(found []*gs_bean.BeanDefinition, t reflect.Type, tag WireTag) error {
	var names []string
	for _, b := range found {
		names = append(names, b.String())
	}
	s := fmt.Sprintf("found %d beans of type %s", len(found), t)
	if tag.beanName != "" {
		s += fmt.Sprintf(" named %q", tag.beanName)
	}
	s += fmt.Sprintf(": [%s]; register them under conditions so that only one is active", strings.Join(names, ", "))
	if tag.beanName == "" {
		s += ", or name the one you want in the tag"
	}
	return errutil.Explain(nil, "%s", s)
}

// getBean retrieves a single bean of the given type that matches the WireTag.
// Behavior:
// - Validates the type is suitable for injection.
// - Filters by bean name if WireTag.beanName is set.
// - Respects WireTag.nullable; returns nil if no matching bean and nullable.
// - Returns an error if multiple matching beans are found.
// - The bean is wired before returning.
func (c *Injector) getBean(t reflect.Type, tag WireTag, owner string, stack *Stack) (*gs_bean.BeanDefinition, error) {
	// Ensure the target type is valid for injection.
	if !typeutil.IsBeanInjectionTarget(t) {
		return nil, errutil.Explain(nil, "%s is not a valid injection target type", t.String())
	}

	// The "*" wildcard only has meaning for collection injection. Reject it here so a
	// single-bean field never silently resolves to nothing (e.g. the nullable tag "*?").
	if tag.beanName == "*" {
		return nil, errutil.Explain(nil, "the * wildcard is not allowed for single bean injection, tag %q", tag)
	}

	// Every bean registered for the type is a candidate; the tag's name (if
	// any) narrows them down. Both sets go into the log so a decision can be
	// read backwards: owner + type locate the injection point, candidates
	// show what was available, and bean is what the tag selected.
	var foundBeans []*gs_bean.BeanDefinition
	for _, b := range c.beansByType[t] {
		if tag.beanName == "" || tag.beanName == b.GetName() {
			foundBeans = append(foundBeans, b)
		}
	}
	if len(foundBeans) == 0 {
		if tag.nullable {
			log.Info(context.Background(), gs.BeanWireTag, "bean not found (nullable)",
				log.String("owner", owner), log.String("type", t.String()), log.String("tag", tag.String()),
				log.Strings("candidates", beanNames(c.beansByType[t])))
			return nil, nil
		}
		log.Info(context.Background(), gs.BeanWireTag, "bean not found",
			log.String("owner", owner), log.String("type", t.String()), log.String("tag", tag.String()),
			log.Strings("candidates", beanNames(c.beansByType[t])))
		return nil, errutil.Explain(nil, "%s", c.explainMissing(t, tag.beanName, stack))
	}

	// Multiple candidates are an error, not a "pick the best one" situation.
	// Java Spring resolves this with @Primary; Go-Spring deliberately does not
	// offer an equivalent, because the container would then be silently choosing
	// on your behalf. Instead, resolve the conflict explicitly:
	//   1. name the bean you want in the wire tag, e.g. autowire:"primary";
	//   2. or register the beans under condition flags (e.g. OnProperty) so
	//      only one of them exists at runtime.
	if len(foundBeans) > 1 {
		names := beanNames(foundBeans)
		log.Info(context.Background(), gs.BeanWireTag, "bean ambiguity",
			log.String("owner", owner), log.String("type", t.String()), log.String("tag", tag.String()),
			log.Strings("candidates", names))
		return nil, explainAmbiguous(foundBeans, t, tag)
	}

	b := foundBeans[0]
	log.Info(context.Background(), gs.BeanWireTag, "bean matched",
		log.String("owner", owner), log.String("type", t.String()), log.String("tag", tag.String()),
		log.Strings("candidates", beanNames(c.beansByType[t])), log.String("bean", b.String()))
	if err := c.wireBean(b, stack); err != nil {
		return nil, err
	}
	return b, nil
}

// getBeans retrieves a collection (slice or map) of beans matching the element type.
// Supports optional WireTags for ordering and selection.
// - Tags with '*' act as a wildcard for remaining unordered beans.
// - Tags marked nullable are skipped if not found.
// - Ensures deterministic order: before '*' -> '*' -> after '*'.
// - Returns an error if required beans are missing or duplicates are detected.
// - Each returned bean is wired before inclusion.
func (c *Injector) getBeans(t reflect.Type, tags []WireTag, nullable bool,
	stack *Stack) ([]*gs_bean.BeanDefinition, error) {

	et := t.Elem()
	if !typeutil.IsBeanInjectionTarget(et) {
		return nil, errutil.Explain(nil, "%s is not a valid injection target type", t.String())
	}

	beans := c.beansByType[et]
	// Capture the candidate set before the tags reorder and filter it.
	candidates := beanNames(beans)

	// Process bean tags to filter and order beans
	if len(tags) > 0 {
		var (
			anyBeans  []*gs_bean.BeanDefinition // beans to be placed in the '*' section
			afterAny  []int                     // beans to appear after the '*'
			beforeAny []int                     // beans to appear before the '*'
		)
		foundAny := false
		for _, item := range tags {

			// If we see the "*" wildcard, record its presence
			if item.beanName == "*" {
				if foundAny {
					return nil, errutil.Explain(nil, "more than one * in collection tags %q", tags)
				}
				foundAny = true
				continue
			}

			// Find beans with the specified name
			var matched []int
			for i, b := range beans {
				if item.beanName == b.GetName() {
					matched = append(matched, i)
				}
			}

			// Error if there are multiple beans with the same name: later
			// registrations never override earlier ones, and there is no
			// @Primary-style winner. Make the beans mutually exclusive with
			// condition flags (e.g. OnProperty) so only one registers.
			if len(matched) > 1 {
				var names []string
				for _, i := range matched {
					names = append(names, beans[i].String())
				}
				log.Info(context.Background(), gs.BeanWireTag, "bean ambiguity",
					log.String("owner", stack.owner()), log.String("type", t.String()), log.String("tag", item.String()),
					log.Strings("candidates", names))
				var found []*gs_bean.BeanDefinition
				for _, i := range matched {
					found = append(found, beans[i])
				}
				return nil, explainAmbiguous(found, t.Elem(), item)
			}

			// Error if no matching bean is found (unless the tag is nullable)
			if len(matched) == 0 {
				if item.nullable {
					continue
				}
				return nil, errutil.Explain(nil, "%s", c.explainMissing(t.Elem(), item.beanName, stack))
			}

			// Classify beans as before or after the '*'
			if foundAny {
				afterAny = append(afterAny, matched[0])
			} else {
				beforeAny = append(beforeAny, matched[0])
			}
		}

		// For the '*' wildcard, include all other beans that were not explicitly listed
		if foundAny {
			temp := append(beforeAny, afterAny...)
			for i := range len(beans) {
				if slices.Contains(temp, i) {
					continue
				}
				anyBeans = append(anyBeans, beans[i])
			}
		}

		// Assemble beans in the correct order: beforeAny -> anyBeans -> afterAny
		n := len(beforeAny) + len(anyBeans) + len(afterAny)
		arr := make([]*gs_bean.BeanDefinition, 0, n)
		for _, i := range beforeAny {
			arr = append(arr, beans[i])
		}
		sort.SliceStable(anyBeans, func(i, j int) bool {
			return anyBeans[i].GetName() < anyBeans[j].GetName()
		})
		for _, b := range anyBeans {
			arr = append(arr, b)
		}
		for _, i := range afterAny {
			arr = append(arr, beans[i])
		}
		beans = arr

	} else {
		arr := make([]*gs_bean.BeanDefinition, 0, len(beans))
		for _, b := range beans {
			arr = append(arr, b)
		}
		sort.SliceStable(arr, func(i, j int) bool {
			return arr[i].GetName() < arr[j].GetName()
		})
		beans = arr
	}

	// Handle the case where no beans were found
	if len(beans) == 0 {
		if nullable {
			log.Info(context.Background(), gs.BeanWireTag, "beans collected",
				log.String("owner", stack.owner()), log.String("type", t.String()), log.String("tag", toWireString(tags)),
				log.Bool("nullable", true), log.Strings("candidates", candidates))
			return nil, nil
		}
		log.Info(context.Background(), gs.BeanWireTag, "beans not found",
			log.String("owner", stack.owner()), log.String("type", t.String()), log.String("tag", toWireString(tags)),
			log.Strings("candidates", candidates))
		if len(tags) > 0 {
			return nil, errutil.Explain(nil, "%s, collection tags %q", c.explainMissing(t.Elem(), "", stack), toWireString(tags))
		}
		return nil, errutil.Explain(nil, "%s", c.explainMissing(t.Elem(), "", stack))
	}

	seen := make(map[*gs_bean.BeanDefinition]struct{}, len(beans))
	for _, b := range beans {
		if _, ok := seen[b]; ok {
			return nil, errutil.Explain(nil, "duplicate bean %s in collection, tags: %q", b.String(), toWireString(tags))
		}
		seen[b] = struct{}{}
	}

	for _, b := range beans {
		if err := c.wireBean(b, stack); err != nil {
			return nil, err
		}
	}
	log.Info(context.Background(), gs.BeanWireTag, "beans collected",
		log.String("owner", stack.owner()), log.String("type", t.String()), log.String("tag", toWireString(tags)),
		log.Strings("candidates", candidates), log.Strings("beans", beanNames(beans)))
	return beans, nil
}

// autowire injects dependencies into the given reflect.Value according to the tag string.
// - Supports single beans, slices, and maps.
// - Resolves placeholders (e.g., ${...}) from configuration.
// - Honors nullable tags, including the forceAutowireIsNullable setting.
// - Populates slices/maps with wired bean values, sorting slices by bean name.
// - Records Lazy-typed slots for the resolution pass instead of resolving them here.
func (c *Injector) autowire(v reflect.Value, str string, stack *Stack, at string) error {
	// Resolve placeholder expressions (e.g., ${...}) from configuration
	str, err := conf.Resolve(c.props.Data(), str)
	if err != nil {
		return err
	}

	// A Lazy-typed slot is recorded, not resolved: the handle is handed over now
	// and filled by the resolution pass in [Injecting.Refresh]. Because the slot
	// is a type, it works on constructor parameters as well as fields; recording
	// needs the slot's address, which every injection target (field or argument
	// storage) provides.
	if v.CanAddr() && gs_lazy.IsLazy(v.Type()) {
		value := v.Addr().Interface().(gs_lazy.Value)
		if !typeutil.IsBeanType(value.Type()) {
			return errutil.Explain(nil, "lazy slot target %s is not a bean type", value.Type())
		}
		value.Alloc() // the cell must exist before the caller copies the slot
		tag := parseWireTag(str)
		if c.forceAutowireIsNullable {
			tag.nullable = true
		}
		stack.lazyRefs = append(stack.lazyRefs, lazyRef{value: value, tag: tag, owner: stack.owner(), at: at})
		return nil
	}

	switch v.Kind() {
	case reflect.Array: // do nothing
		return nil
	case reflect.Map, reflect.Slice:
		{
			// Handle collection types
			var nullable bool
			var tags []WireTag

			// Parse the tag string to determine nullability and tag list
			if str != "" {
				nullable = true
				if str != "?" {
					for s := range strings.SplitSeq(str, ",") {
						g := parseWireTag(s)
						tags = append(tags, g)
						if !g.nullable {
							nullable = false
						}
					}
				}
			}

			// If forced nullable mode is enabled, override all tags
			if c.forceAutowireIsNullable {
				for i := range len(tags) {
					tags[i].nullable = true
				}
				nullable = true
			}

			// Retrieve the beans matching the tag and type
			beans, err := c.getBeans(v.Type(), tags, nullable, stack)
			if err != nil {
				return err
			}

			// Populate the collection field with the resolved beans
			switch v.Kind() {
			case reflect.Slice:
				ret := reflect.MakeSlice(v.Type(), 0, 0)
				for _, b := range beans {
					ret = reflect.Append(ret, b.GetValue())
				}
				v.Set(ret)
			case reflect.Map:
				// Non-string map keys are an uncommon invalid injection target; keeping the
				// check here avoids adding noise to the common collection lookup path.
				if v.Type().Key().Kind() != reflect.String {
					return errutil.Explain(nil, "map key should be string, got %s", v.Type().Key())
				}
				ret := reflect.MakeMap(v.Type())
				for _, b := range beans {
					ret.SetMapIndex(reflect.ValueOf(b.GetName()), b.GetValue())
				}
				v.Set(ret)
			default: // unreachable: only Slice and Map reach this block
			}
			return nil
		}
	default:
		// Handle single bean injection
		g := parseWireTag(str)
		if c.forceAutowireIsNullable {
			g.nullable = true
		}
		b, err := c.getBean(v.Type(), g, stack.owner(), stack)
		if err != nil {
			return err
		}
		if b != nil {
			v.Set(b.GetValue())
		}
		return nil
	}
}

// wireBean fully constructs, injects dependencies, and initializes the given BeanDefinition.
// Steps:
//  1. Wires beans declared in GetDependsOn() recursively.
//  2. Pushes the bean onto the wiring stack. Destroy callbacks are not
//     registered here; after wiring completes they are collected in
//     dependency-safe order (see getSortedDestroyers).
//  3. Detects circular dependencies; returns error if detected.
//  4. Invokes the bean's constructor (if any) via getBeanValue.
//  5. Performs field-level wiring using wireBeanValue.
//  6. Calls the bean's Init callback if defined.
//
// After completion, bean status is set to StatusWired and popped from the stack.
func (c *Injector) wireBean(b *gs_bean.BeanDefinition, stack *Stack) (err error) {

	// If the bean is already being created (StatusCreating), we have a circular dependency
	// because it's already in the current call stack and being re-entered recursively.
	// Circular dependencies cannot be resolved without a Lazy slot.
	if b.GetStatus() == gs_bean.StatusCreating {
		err := errutil.Explain(nil, "circular autowire dependency detected")
		return gs.WrapInjectErr(b.String(), err)
	}

	// If the bean is already on the current wiring path (pushed but not yet
	// popped), a dependency is re-entering it while its fields are still
	// being wired. Return as-is so the caller observes the partially wired
	// bean instead of re-entering it. Fully wired beans are never on the
	// path — they were popped — and are skipped below instead.
	if _, ok := stack.beanCycle[b]; ok {
		return nil
	}

	stack.pushBean(b)
	defer stack.popBean()
	// Registered after pushBean so it runs before popBean unwinds the path:
	// the innermost failing wireBean records the full path still on the stack.
	defer func() {
		if err != nil && stack.failedPath == nil {
			stack.failedPath = stack.path()
		}
	}()

	// Skip beans whose construction already ran in this refresh:
	// StatusCreated means the constructor succeeded (field wiring is either
	// in progress on the current path — that case already returned above via
	// beanCycle — or was abandoned by an earlier failed pass), and
	// StatusWired means the bean is fully wired and initialized. Neither
	// needs to be created again.
	if b.GetStatus() >= gs_bean.StatusCreated {
		return nil
	}

	var dependsOn []string
	for _, s := range b.GetDependsOn() {
		dependsOn = append(dependsOn, beanIDString(s))
	}
	log.Info(context.Background(), gs.BeanWireTag, "wire bean",
		log.String("bean", b.String()), log.Int("depth", len(stack.beanStack)),
		log.Strings("path", stack.path()), log.Strings("depends_on", dependsOn))

	// Mark the bean as currently being created
	b.SetStatus(gs_bean.StatusCreating)

	// Wire all dependent beans before creating the current bean
	for _, s := range b.GetDependsOn() {
		found := c.findBeans(s)
		// An unmet DependsOn is not an error today, so it is logged: a typo
		// in the bean id would otherwise drop the dependency silently.
		log.Info(context.Background(), gs.BeanWireTag, "depends on resolved",
			log.String("owner", b.String()), log.String("bean_id", beanIDString(s)),
			log.Strings("beans", beanNames(found)))
		for _, d := range found {
			if err := c.wireBean(d, stack); err != nil {
				return err
			}
		}
	}

	if c.validate {
		if b.Callable() != nil {
			if err := b.Callable().Validate(NewArgContext(c, stack)); err != nil {
				return gs.WrapInjectErr(b.String(), err, "validate constructor arguments failed")
			}
		}
		b.SetStatus(gs_bean.StatusCreated)
		if err := c.validateBeanValue(b, stack); err != nil {
			return err
		}
		b.SetStatus(gs_bean.StatusWired)
		return nil
	}

	// Retrieve the actual value for the bean (e.g., via its factory method)
	v, err := c.getBeanValue(b, stack)
	if err != nil {
		return err
	}

	b.SetStatus(gs_bean.StatusCreated)

	// If the bean is valid, inject its internal dependencies
	if v.IsValid() {

		// Perform field-level wiring on the bean value
		if err = c.wireBeanValue(b, stack); err != nil {
			return err
		}

		// Invoke the bean's initialization method if defined
		if b.GetInit() != nil {
			fnValue := reflect.ValueOf(b.GetInit())
			out := fnValue.Call([]reflect.Value{b.GetValue()})
			if len(out) > 0 && !out[0].IsNil() {
				err = out[0].Interface().(error)
				return gs.WrapInjectErr(b.String(), err, "init callback failed")
			}
		}
	}

	// Mark the bean as fully wired and remove it from the stack
	b.SetStatus(gs_bean.StatusWired)
	return nil
}

// getBeanValue invokes the constructor (if present) of a bean and handles return values and errors.
func (c *Injector) getBeanValue(b *gs_bean.BeanDefinition, stack *Stack) (reflect.Value, error) {

	// If there is no constructor, return the pre-existing value
	if b.Callable() == nil {
		return b.GetValue(), nil
	}

	// Invoke the constructor
	out, err := b.Callable().Call(NewArgContext(c, stack))
	if err != nil {
		if c.forceAutowireIsNullable {
			log.Warn(context.Background(), gs.BeanWireTag, "construct bean failed", log.String("bean", b.String()), log.Err(err))
			return reflect.Value{}, nil
		}
		return reflect.Value{}, gs.WrapInjectErr(b.String(), err, "call constructor failed")
	}

	// Check if the last return value is an error
	if o := out[len(out)-1]; typeutil.IsErrorType(o.Type()) {
		if err, ok := o.Interface().(error); ok && err != nil {
			if c.forceAutowireIsNullable {
				log.Warn(context.Background(), gs.BeanWireTag, "construct bean failed", log.String("bean", b.String()), log.Err(err))
				return reflect.Value{}, nil
			}
			return reflect.Value{}, gs.WrapInjectErr(b.String(), err, "constructor returned error")
		}
	}

	// Assign the returned value to the bean
	if val := out[0]; typeutil.IsBeanType(val.Type()) {
		// Convert interface values to pointers if necessary
		if !val.IsNil() && val.Kind() == reflect.Interface && typeutil.IsPropBindingTarget(val.Elem().Type()) {
			v := reflect.New(val.Elem().Type())
			v.Elem().Set(val.Elem())
			b.GetValue().Set(v)
		} else {
			b.GetValue().Set(val)
		}
	} else {
		b.GetValue().Elem().Set(val)
	}

	// Ensure the value is not nil
	if b.GetValue().IsNil() {
		err := errutil.Explain(nil, "constructor returned nil")
		return reflect.Value{}, gs.WrapInjectErr(b.String(), err)
	}

	// If the value is an interface, unwrap it
	v := b.GetValue()
	if v.Kind() == reflect.Interface {
		v = v.Elem()
	}
	return v, nil
}

// validateBeanValue checks a bean's struct fields against a fresh zero value of
// its type: no constructor ran, so there is no instance to inspect, but the
// field tags, dependency lookups and configuration bindings are the same.
func (c *Injector) validateBeanValue(b *gs_bean.BeanDefinition, stack *Stack) error {
	t := b.GetType()
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	v := reflect.New(t).Elem()
	typeName := t.Name()
	if typeName == "" {
		typeName = t.String()
	}
	return c.wireStruct(b, v, t, conf.BindParam{Path: typeName}, stack)
}

// wireBeanValue injects dependencies into all struct fields of the given bean value.
func (c *Injector) wireBeanValue(b *gs_bean.BeanDefinition, stack *Stack) error {
	v := b.GetValue()
	if v.Kind() == reflect.Interface {
		v = v.Elem()
	}
	t := v.Type()

	// Dereference pointers to obtain the underlying struct
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
		t = t.Elem()
	}

	// If it's not a struct, nothing to wire
	if v.Kind() != reflect.Struct {
		return nil
	}

	// Use the type name for binding paths
	typeName := t.Name()
	if typeName == "" {
		typeName = t.String()
	}

	param := conf.BindParam{Path: typeName}
	return c.wireStruct(b, v, t, param, stack)
}

// wireStruct inspects each field of a struct and performs wiring as needed.
// - Handles 'autowire' and 'inject' tags for dependency injection.
// - Handles 'value' tags for configuration binding.
// - Supports anonymous/embedded structs recursively.
func (c *Injector) wireStruct(b *gs_bean.BeanDefinition, v reflect.Value, t reflect.Type, opt conf.BindParam, stack *Stack) error {
	for i := range t.NumField() {
		ft := t.Field(i)
		fv := v.Field(i)

		// Patch unexported fields so they can be set via reflection
		if !fv.CanInterface() {
			fv = patchutil.PatchValue(fv)
		}

		fieldPath := opt.Path + "." + ft.Name

		// Look for "autowire" or "inject" tags
		tag, ok := ft.Tag.Lookup("autowire")
		if !ok {
			tag, ok = ft.Tag.Lookup("inject")
		}
		if ok {
			if err := c.autowire(fv, tag, stack, "field "+ft.Name); err != nil {
				return gs.WrapInjectErr(b.String(), err, "field %s", ft.Name)
			}
			continue
		}

		subParam := conf.BindParam{
			Key:  opt.Key,
			Path: fieldPath,
		}

		// If the field has a "value" tag, bind configuration to it
		if tag, ok = ft.Tag.Lookup("value"); ok {
			if err := subParam.BindTag(tag, ft.Tag); err != nil {
				return gs.WrapInjectErr(b.String(), err)
			}
			if ft.Anonymous && ft.Type.Kind() == reflect.Struct {
				// Recursively process embedded structs
				if err := c.wireStruct(b, fv, ft.Type, subParam, stack); err != nil {
					return err
				}
			} else {
				// Refresh the field value from configuration
				if err := c.props.RefreshField(fv.Addr(), subParam); err != nil {
					return gs.WrapInjectErr(b.String(), err, "field %s", ft.Name)
				}
			}
			continue
		}

		// Recursively process anonymous struct fields
		if ft.Anonymous && ft.Type.Kind() == reflect.Struct {
			if err := c.wireStruct(b, fv, ft.Type, subParam, stack); err != nil {
				return err
			}
		}
	}
	return nil
}

// beanDep tracks a bean's dependencies for topological sorting during shutdown.
// It is used to ensure beans are destroyed in the reverse order of their creation.
type beanDep struct {
	current *gs_bean.BeanDefinition   // The bean being tracked
	depends []*gs_bean.BeanDefinition // Beans that current bean depends on
}

// isDependOn reports whether this bean depends on the given bean.
func (d *beanDep) isDependOn(b *gs_bean.BeanDefinition) bool {
	return slices.Contains(d.depends, b)
}

// dependOn adds the given bean to this dependency's dependency list
// if it is not already present.
func (d *beanDep) dependOn(b *gs_bean.BeanDefinition) {
	if d.isDependOn(b) {
		return
	}
	d.depends = append(d.depends, b)
}

// lazyRef is one Lazy-typed slot encountered during wiring: the slot and the
// tag selecting its bean (name/nullability). The resolution pass in
// [Injecting.Refresh] drains these after the roots are wired.
type lazyRef struct {
	value gs_lazy.Value
	tag   WireTag
	owner string // the bean holding the slot, logged when the slot is resolved
	at    string // where the slot sits in the owner, e.g. "field R"
}

// Stack holds per-refresh state used while wiring beans.
//
// beanStack records the current recursive wiring path. When a bean is pushed
// while another bean is already on the stack, the previous top bean is recorded
// as depending on the new bean. This captures both creation order and the
// reverse destroy order.
//
// beanCycle mirrors beanStack as a set for fast membership checks. It prevents
// re-entering a bean that is already on the current path and avoids adding
// self-dependencies to the destroy graph.
//
// beanDepMap stores the dependency graph used to sort destroy callbacks after
// all beans have been wired.
//
// failedPath is the wiring path captured at the innermost failure, reported
// with the wiring error so it shows what pulled the failing bean in.
type Stack struct {
	beanStack  []*gs_bean.BeanDefinition
	beanCycle  map[*gs_bean.BeanDefinition]struct{}
	beanDepMap map[*gs_bean.BeanDefinition]*beanDep
	lazyRefs   []lazyRef // Lazy-typed slots filled after wiring
	failedPath []string  // wiring path at the point of failure, if any
}

// NewStack creates the per-refresh wiring state.
func NewStack() *Stack {
	return &Stack{
		beanCycle:  make(map[*gs_bean.BeanDefinition]struct{}),
		beanDepMap: make(map[*gs_bean.BeanDefinition]*beanDep),
	}
}

// owner returns the bean currently being wired, or "" when the stack is empty
// (root beans, the lazy resolution pass).
func (s *Stack) owner() string {
	if len(s.beanStack) == 0 {
		return ""
	}
	return s.beanStack[len(s.beanStack)-1].String()
}

// path returns the beans on the current wiring path, root first.
func (s *Stack) path() []string {
	names := make([]string, len(s.beanStack))
	for i, b := range s.beanStack {
		names[i] = b.String()
	}
	return names
}

// pushBean enters a bean on the current wiring path.
// If another bean is already on top of the stack, that bean depends on b.
func (s *Stack) pushBean(b *gs_bean.BeanDefinition) {
	if len(s.beanStack) > 0 {
		s.beanDepMap[s.beanStack[len(s.beanStack)-1]].dependOn(b)
	}
	s.beanCycle[b] = struct{}{}
	s.beanStack = append(s.beanStack, b)
	if _, ok := s.beanDepMap[b]; !ok {
		s.beanDepMap[b] = &beanDep{current: b}
	}
}

// popBean leaves the current bean wiring path.
func (s *Stack) popBean() {
	b := s.beanStack[len(s.beanStack)-1]
	delete(s.beanCycle, b)
	s.beanStack[len(s.beanStack)-1] = nil // avoid memory leak
	s.beanStack = s.beanStack[:len(s.beanStack)-1]
}

// getBeforeDeps returns beanDeps that the given beanDep depends on.
// These must appear BEFORE it in topological sort order (creation order).
// Inversion happens later when we iterate from Back() for destruction.
func getBeforeDeps(beanDeps *list.List, elem any) *list.List {
	d := elem.(*beanDep)
	result := list.New()
	for e := beanDeps.Front(); e != nil; e = e.Next() {
		c := e.Value.(*beanDep)
		if d.isDependOn(c.current) {
			result.PushBack(c)
		}
	}
	return result
}

// preStopper mirrors gs.PreStopper structurally. The container sits below
// the package that names the type, so it asserts the method set directly and
// hands the callbacks up; the app runs them before any server stops.
type preStopper interface {
	PreStop(ctx context.Context)
}

// getSortedShutdownCallbacks returns the destroyers and the PreStoppers in
// safe execution order.
//
// Dependency: A depends on B (A → B)
// Topo sort result (creation order): B A  (B must be created before A)
// Destroy order (reverse iteration): A B  (A must be destroyed before B)
//
// We iterate from Back() because destruction is the inverse of creation; the
// PreStoppers ride the same walk so both lists cover exactly the wired beans.
func (s *Stack) getSortedShutdownCallbacks() ([]func(), []func(context.Context), error) {

	// Helper to wrap a bean's destroy method as a no-argument function
	destroy := func(v reflect.Value, fn any) func() {
		return func() {
			fnValue := reflect.ValueOf(fn)
			out := fnValue.Call([]reflect.Value{v})
			if len(out) > 0 && !out[0].IsNil() {
				log.Record(context.Background(), log.ErrorLevel, log.TagAppDef, 2,
					log.Err(fmt.Errorf("%v", out[0].Interface())), log.Msgf("%v", out[0].Interface()))
			}
		}
	}

	beanDeps := list.New()
	for _, d := range s.beanDepMap {
		beanDeps.PushBack(d)
	}

	// Topological sort produces creation order (dependencies first).
	//
	// The error branch is unreachable in practice: wireBean rejects circular
	// dependencies up front (the StatusCreating check), so the dependency
	// graph recorded in beanDepMap is acyclic and the sort cannot fail. The
	// branch is kept only as a safety net.
	beanDeps, err := gs_util.TopologicalSort(beanDeps, getBeforeDeps)
	if err != nil {
		return nil, nil, errutil.Explain(err, "sort destroy callbacks failed")
	}

	var ret []func()
	var preStoppers []func(context.Context)
	for e := beanDeps.Back(); e != nil; e = e.Prev() {
		d := e.Value.(*beanDep).current
		if d.GetDestroy() != nil {
			ret = append(ret, destroy(d.GetValue(), d.GetDestroy()))
		}
		// Interface() hands back the concrete value behind an interface-typed
		// bean (a Server, an Observer), so the method set checked is the one
		// the bean actually has.
		if ps, ok := d.Interface().(preStopper); ok {
			preStoppers = append(preStoppers, ps.PreStop)
		}
	}
	return ret, preStoppers, nil
}

// ArgContext provides runtime context when calling bean factory functions.
// It exposes access to configuration properties, bean lookups, condition checks,
// and allows wiring of parameters during construction.
type ArgContext struct {
	c     *Injector
	stack *Stack
}

// NewArgContext constructs a new ArgContext for a wiring operation.
func NewArgContext(c *Injector, stack *Stack) *ArgContext {
	return &ArgContext{c: c, stack: stack}
}

// Has checks whether a configuration key is present.
func (a *ArgContext) Has(key string) bool {
	return a.c.props.Data().Exists(key)
}

// Prop retrieves a property value, with optional default.
func (a *ArgContext) Prop(key string) (string, bool) {
	return a.c.props.Data().Value(key)
}

// Find retrieves beans matching the given selector.
func (a *ArgContext) Find(beanID gs.BeanID) ([]gs.ConditionBean, error) {
	beans := a.c.findBeans(beanID)
	var ret []gs.ConditionBean
	for _, bean := range beans {
		ret = append(ret, bean)
	}
	return ret, nil
}

// Check evaluates a condition against the current ArgContext.
func (a *ArgContext) Check(c gs.Condition) (bool, error) {
	return c.Matches(a)
}

// Bind binds configuration data into the provided reflect.Value
// based on the given struct tag.
func (a *ArgContext) Bind(v reflect.Value, tag string) error {
	return conf.Bind(a.c.props.Data(), v, tag)
}

// Wire performs dependency injection on the given reflect.Value
// using the specified tag, leveraging the current wiring stack.
func (a *ArgContext) Wire(v reflect.Value, tag string) error {
	return a.c.autowire(v, tag, a.stack, "a constructor argument")
}
