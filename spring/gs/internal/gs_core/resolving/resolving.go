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

package resolving

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"

	"go-spring.org/log"
	"go-spring.org/spring/gs/internal/gs"
	"go-spring.org/spring/gs/internal/gs_bean"
	"go-spring.org/spring/gs/internal/gs_cond"
	"go-spring.org/spring/gs/internal/gs_init"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/funcutil"
)

// Resolving is the core container managing BeanDefinitions.
// It supports registering beans, applying modules, scanning configuration beans,
// resolving conditional beans, and checking for duplicates.
type Resolving struct {
	beans []*gs_bean.BeanDefinition // all beans managed by the container
}

// New creates an empty Resolving instance.
func New() *Resolving {
	return &Resolving{}
}

// Beans returns all bean definitions that are not marked as deleted (StatusDeleted).
func (c *Resolving) Beans() []*gs_bean.BeanDefinition {
	var beans []*gs_bean.BeanDefinition
	for _, b := range c.beans {
		if b.GetStatus() == gs_bean.StatusDeleted {
			continue
		}
		beans = append(beans, b)
	}
	return beans
}

// All returns every bean definition, the ones a condition dropped included;
// the injecting phase reads those to explain a missing dependency.
func (c *Resolving) All() []*gs_bean.BeanDefinition {
	return c.beans
}

// Provide registers a new bean definition in the container.
// objOrCtor may be an existing instance or a constructor function.
// The returned BeanDefinition has caller information populated.
// It is the registrar handed to modules, which take no context yet; until
// they do, a registration logs against a root of its own.
func (c *Resolving) Provide(objOrCtor any, args ...gs.Arg) *gs_bean.BeanDefinition {
	b := gs_bean.NewBean(objOrCtor, args...)
	c.beans = append(c.beans, b)
	b = b.Caller(2)
	log.Debug(log.RootFields(), log.TagAppDef, "container bean provided", func() []log.Field {
		return []log.Field{log.String("bean", b.String())}
	})
	return b
}

// Refresh performs the resolving phase of the container lifecycle.
// It merges beans, applies modules, scans configurations, resolves conditions,
// and checks for duplicates. ctx is the application's startup context: this
// phase logs against it and evaluates conditions under it.
func (c *Resolving) Refresh(ctx context.Context, p flatten.Storage) error {
	globalBeans := gs_init.Beans()
	globalModules := gs_init.Modules()
	log.Debug(ctx, log.TagAppDef, "resolving phase: merging container beans, global beans and modules", func() []log.Field {
		return []log.Field{
			log.Int("container_beans", len(c.beans)),
			log.Int("global_beans", len(globalBeans)),
			log.Int("modules", len(globalModules)),
		}
	})

	c.beans = append(globalBeans, c.beans...)
	if err := c.applyModules(ctx, p, globalModules); err != nil {
		return errutil.Explain(err, "apply modules failed")
	}

	log.Debug(ctx, log.TagAppDef, "resolving phase: beans after module application", func() []log.Field {
		return []log.Field{log.Int("beans", len(c.beans))}
	})

	if err := c.scanConfigurations(ctx); err != nil {
		return errutil.Explain(err, "scan configurations failed")
	}
	log.Debug(ctx, log.TagAppDef, "resolving phase: beans after config scanning", func() []log.Field {
		return []log.Field{log.Int("beans", len(c.beans))}
	})

	if err := c.resolveBeans(ctx, p); err != nil {
		return errutil.Explain(err, "resolve beans failed")
	}

	if err := c.checkDuplicateBeans(ctx); err != nil {
		return errutil.Explain(err, "check duplicate beans failed")
	}

	active := len(c.Beans())
	log.Debug(ctx, log.TagAppDef, "resolving phase complete", func() []log.Field {
		return []log.Field{log.Int("active_beans", active)}
	})
	return nil
}

// applyModules iterates over the given modules and executes those without a
// condition or whose conditions match the given context. ctx is handed to every
// module that runs.
func (c *Resolving) applyModules(ctx context.Context, p flatten.Storage, modules []gs_init.Module) error {
	cc := &ConditionContext{props: p, r: c}
	for _, m := range modules {
		if m.Condition != nil {
			if ok, err := m.Condition.Matches(ctx, cc); err != nil {
				return errutil.Explain(err, "failed to apply module at %s", m.FileLine)
			} else if !ok {
				if gs.BeanWireLogEnabled() {
					log.Info(ctx, gs.BeanWireTag, "module skipped",
						log.String("module", m.FileLine), log.String("condition", fmt.Sprintf("%s", m.Condition)))
				}
				continue
			}
		}
		if err := m.ModuleFunc(ctx, c, p); err != nil {
			return errutil.Explain(err, "failed to apply module at %s", m.FileLine)
		}
		log.Debug(ctx, log.TagAppDef, "module applied", func() []log.Field {
			return []log.Field{log.String("module", m.FileLine)}
		})
	}
	return nil
}

// scanConfigurations iterates over all beans with a non-nil configuration.
// For each configuration bean, its methods are scanned to register new beans.
// Newly discovered beans are appended to the container's bean list.
func (c *Resolving) scanConfigurations(ctx context.Context) error {
	tempBeans := c.beans
	for _, b := range tempBeans {
		if b.GetConfiguration() == nil {
			continue
		}
		beans, err := c.scanConfiguration(ctx, b)
		if err != nil {
			return errutil.Explain(err, "failed to scan configuration bean %s", b)
		}
		c.beans = append(c.beans, beans...)
		log.Debug(ctx, log.TagAppDef, "config bean scanned", func() []log.Field {
			return []log.Field{log.String("bean", b.String()), log.Int("children", len(beans))}
		})
	}
	return nil
}

// scanConfiguration scans the methods of a configuration bean (bd) and
// registers methods as new beans according to include/exclude regex patterns.
//   - If Includes is empty, defaults to methods matching "New.*".
//   - Methods matching any Exclude pattern are skipped.
//   - Each registered bean gets a name "<ConfigBeanName>_<MethodName>"
//     and a condition OnBeanID of the configuration bean.
func (c *Resolving) scanConfiguration(ctx context.Context, bd *gs_bean.BeanDefinition) ([]*gs_bean.BeanDefinition, error) {
	var (
		includes []*regexp.Regexp
		excludes []*regexp.Regexp
	)

	param := bd.GetConfiguration()

	patterns := param.Includes
	if len(patterns) == 0 {
		patterns = []string{"New.*"}
	}
	for _, s := range patterns {
		rx, err := regexp.Compile(s)
		if err != nil {
			return nil, errutil.Explain(err, "invalid regexp '%s'", s)
		}
		includes = append(includes, rx)
	}

	patterns = param.Excludes
	for _, s := range patterns {
		rx, err := regexp.Compile(s)
		if err != nil {
			return nil, errutil.Explain(err, "invalid regexp '%s'", s)
		}
		excludes = append(excludes, rx)
	}

	var children []*gs_bean.BeanDefinition
	n := bd.GetType().NumMethod()
	for i := range n {
		m := bd.GetType().Method(i)

		// Skip methods matching any exclusion pattern.
		skip := false
		for _, p := range excludes {
			if p.MatchString(m.Name) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}

		// Register method as a bean if it matches inclusion pattern.
		for _, p := range includes {
			if !p.MatchString(m.Name) {
				continue
			}
			b := gs_bean.NewBean(m.Func.Interface(), bd).
				Name(bd.GetName() + "_" + m.Name).
				Condition(gs_cond.OnBeanID(bd.BeanID()))
			file, line, _ := funcutil.FileLine(m.Func.Interface())
			b.SetFileLine(file, line)
			children = append(children, b)
			log.Trace(ctx, log.TagAppDef, "config method registered", func() []log.Field {
				return []log.Field{log.String("method", m.Name), log.String("bean", b.String())}
			})
			break
		}
	}
	return children, nil
}

// isBeanMatched checks whether a bean matches the given type and name selector.
func isBeanMatched(beanType reflect.Type, name string, b *gs_bean.BeanDefinition) bool {
	if name != "" && name != b.GetName() {
		return false
	}
	if beanType != nil && beanType != b.GetType() {
		if !slices.Contains(b.GetExports(), beanType) {
			return false
		}
	}
	return true
}

// resolveBeans evaluates all beans in the container against their conditions.
// Each bean's status is updated: StatusResolved if all conditions pass,
// or StatusDeleted if any condition fails.
func (c *Resolving) resolveBeans(ctx context.Context, p flatten.Storage) error {
	cc := &ConditionContext{props: p, r: c}
	for _, b := range c.beans {
		if err := cc.resolveBean(ctx, b); err != nil {
			return errutil.Explain(err, "failed to resolve bean %s", b)
		}
	}
	return nil
}

// ConditionContext represents the context for evaluating bean conditions.
type ConditionContext struct {
	r     *Resolving
	props flatten.Storage
}

// resolveBean evaluates all conditions of the given bean within this context.
// - If the bean is already resolving or resolved, it is skipped.
// - If any condition fails, the bean's status is set to StatusDeleted.
// - If all conditions pass, the status is set to StatusResolved.
func (c *ConditionContext) resolveBean(ctx context.Context, b *gs_bean.BeanDefinition) error {
	if b.GetStatus() >= gs_bean.StatusResolving {
		return nil
	}
	b.SetStatus(gs_bean.StatusResolving)
	for _, cond := range b.Conditions() {
		ok, err := cond.Matches(ctx, c)
		if err != nil {
			return errutil.Explain(err, "condition matches failed for bean %s", b)
		}
		log.Trace(ctx, log.TagAppDef, "condition check", func() []log.Field {
			return []log.Field{log.String("bean", b.String()), log.Any("condition", cond), log.Bool("matched", ok)}
		})
		if !ok {
			b.SetStatus(gs_bean.StatusDeleted)
			b.SetRejectedBy(cond)
			// The bean drops out of every candidate set below; with the
			// GS_BEAN_WIRE_LOG switch on, this line appears in the trace, so
			// a missing candidate can be explained from the log.
			if gs.BeanWireLogEnabled() {
				log.Info(ctx, gs.BeanWireTag, "bean deleted",
					log.String("bean", b.String()), log.String("type", b.GetType().String()), log.String("condition", fmt.Sprintf("%s", cond)))
			}
			return nil
		}
	}
	b.SetStatus(gs_bean.StatusResolved)
	log.Debug(ctx, log.TagAppDef, "bean resolved (active)", func() []log.Field {
		return []log.Field{log.String("bean", b.String())}
	})
	return nil
}

// Has returns true if the given configuration key exists in the storage.
func (c *ConditionContext) Has(_ context.Context, key string) bool {
	return c.props.Exists(key)
}

// Prop returns the string value of the given configuration key.
// Returns (value, true) if the key exists, ("", false) otherwise.
func (c *ConditionContext) Prop(_ context.Context, key string) (string, bool) {
	return c.props.Value(key)
}

// Find searches for all active beans matching the given BeanID (type and/or name).
// - Skips beans that are resolving or deleted.
// - Calls resolveBean to ensure each matching bean still satisfies its conditions.
// Returns a slice of ConditionBean and an error if any resolution fails.
func (c *ConditionContext) Find(ctx context.Context, beanID gs.BeanID) ([]gs.ConditionBean, error) {
	var found []gs.ConditionBean
	for _, b := range c.r.beans {
		if b.GetStatus() == gs_bean.StatusResolving || b.GetStatus() == gs_bean.StatusDeleted {
			continue
		}
		if !isBeanMatched(beanID.Type, beanID.Name, b) {
			continue
		}
		if err := c.resolveBean(ctx, b); err != nil {
			return nil, errutil.Explain(err, "find bean by BeanID=%s failed", beanID)
		}
		if b.GetStatus() == gs_bean.StatusDeleted {
			continue
		}
		found = append(found, b)
	}
	log.Trace(ctx, log.TagAppDef, "find beans", func() []log.Field {
		return []log.Field{log.Any("bean_id", beanID), log.Int("found", len(found))}
	})
	return found, nil
}

// checkDuplicateBeans ensures that no two beans share the same type and name.
func (c *Resolving) checkDuplicateBeans(ctx context.Context) error {
	beansByID := make(map[gs.BeanID]*gs_bean.BeanDefinition)
	for _, b := range c.beans {
		if b.GetStatus() == gs_bean.StatusDeleted {
			continue
		}
		for _, t := range append(b.GetExports(), b.GetType()) {
			beanID := gs.BeanID{Name: b.GetName(), Type: t}
			if d, ok := beansByID[beanID]; ok {
				log.Debug(ctx, log.TagAppDef, "duplicate bean detected", func() []log.Field {
					return []log.Field{log.String("bean", b.String()), log.String("conflict", d.String()), log.Any("type", t)}
				})
				return errutil.Explain(nil, "found duplicate beans %s and %s", b, d)
			}
			beansByID[beanID] = b
		}
	}
	log.Debug(ctx, log.TagAppDef, "no duplicate beans detected")
	return nil
}
