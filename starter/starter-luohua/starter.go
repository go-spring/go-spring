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

// Package luohua is a company umbrella starter (the "aggregator/profile"
// archetype) that re-bases go-spring onto a hypothetical company's conventions
// by wiring its standard components, not by re-implementing them.
//
// A company blanket-imports this package and sets spring.luohua.*; each
// capability below composes an existing go-spring starter through its public
// seam — never a private path. Concretely, this edition re-bases:
//
//   - wire vocabulary (propagate.go): luohua's own load-test header and its
//     named business headers, carried by a propagator registered into
//     starter-otel/trace (the G1/G2 seams);
//   - span attributes (observability.go): the context fields luohua attaches
//     to every span.
//
// Standard components + company customization point is the governing rule:
// for every default luohua provides there is an explicit seam (a config key, a
// Register* driver registry, or an OnMissingBean default) through which a user
// who adopts the standard component but wants to customise here can do so.
package StarterLuohua

import (
	"context"

	"go-spring.org/cloud/cache"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/lock"
	"go-spring.org/cloud/security"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-otel/trace"
	StarterRedigo "go-spring.org/starter-redigo"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/i18n"
)

func init() {
	// Armed by any spring.luohua.* key (OnProperty is a prefix check) and
	// gated by the master switch, like every registration below.
	gs.Module(gs.And(gs.OnProperty("spring.luohua"), enabled), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.luohua:=}"); err != nil {
			return err
		}
		log.Info(ctx, tagAppLuohua, "luohua baseline armed")
		return apply(r, c)
	})

	// The capability registrations below are the umbrella's per-capability seams.
	// Each lives in its own file for the implementation, but its registration is
	// collected here so this file is the single place that shows what the starter
	// contributes to the container.

	// identity registers the SSO token validator default (step-aside via OnMissingBean).
	// Armed by any spring.luohua.identity.* key; the secret is required, so a
	// half-configured identity fails startup loudly instead of silently issuing
	// nothing.
	gs.Module(gs.And(gs.OnProperty("spring.luohua.identity"), enabled), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c IdentityConfig
		if err := conf.Bind(p, &c, "${spring.luohua.identity:=}"); err != nil {
			return err
		}
		sso := NewLuohuaSSO(c.Secret, c.Issuer)
		// This is a default: when an application provides its own
		// security.TokenValidator (e.g. a JWT/OIDC verifier), OnMissingBean steps
		// luohua's LuohuaSSO aside rather than competing — the same step-aside the
		// i18n default performs. Without it two TokenValidator beans make the
		// container's single-value autowire ambiguous and startup fails.
		r.Provide(func() *LuohuaSSO { return sso }).
			Name("luohua.identity").
			Condition(gs.OnMissingBean[security.TokenValidator]()).
			As[security.TokenValidator]()
		return nil
	})

	// i18n registers the message catalog default (step-aside via OnMissingBean).
	// Armed by any spring.luohua.i18n.* key. The catalog is a default: if the
	// application registers its own i18n.MessageSource, OnMissingBean steps
	// luohua's aside rather than competing.
	gs.Module(gs.And(gs.OnProperty("spring.luohua.i18n"), enabled), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c I18nConfig
		if err := conf.Bind(p, &c, "${spring.luohua.i18n:=}"); err != nil {
			return err
		}
		r.Provide(func() *i18n.MapSource { return luohuaCatalog(c.DefaultLocale) }).
			Name("luohua.i18n").
			Condition(gs.OnMissingBean[i18n.MessageSource]()).
			As[i18n.MessageSource]()
		return nil
	})

	// loadbalance contributes the company balancer as a Factory bean.
	// The factory bean is the whole extension: the loadbalance manager collects
	// it with the built-in factory, and the name it exports is what a selection
	// rule cites.
	gs.Provide(func() loadbalance.Provider {
		return luohuaLoadBalancerProvider{}
	}).Name(luohuaStrategy)

	// lock registers the locker default (step-aside via OnMissingBean).
	// Armed by spring.luohua.lock=true (OnProperty is a prefix check), gated by
	// the master switch. The default rides the same OnMissingBean step-aside as
	// identity/i18n: consumers autowire lock.Locker and get luohua's baseline
	// only while no backend starter provides its own bean.
	gs.Module(gs.And(gs.OnProperty("spring.luohua.lock"), enabled), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		r.Provide(lockDefault).
			Name("luohua.lock").
			Condition(gs.OnMissingBean[lock.Locker]()).
			As[lock.Locker]()
		return nil
	})

	// memory_cache registers the in-process cache as a *cache.Cache bean under
	// the company-wide name "luohua" — autowire it as `cache.Cache` with tag
	// "luohua". Un-injected, the bean never instantiates, so no config gate is
	// needed.
	gs.Provide(func(obs cache.Observer) (*cache.Cache, error) {
		return cache.New(&byteCache{m: make(map[string]luohuaValue)}, cache.WithObserver(obs))
	}).Name("luohua")

	// propagate registers luohua's wire vocabulary into the otel trace propagator.
	trace.RegisterPropagator(propagatorName, luohuaPropagator{})

	// redigo registers the luohua pool-assembly driver for the redis starter.
	gs.Provide(func(c RedisConfig) StarterRedigo.Driver {
		return RedisDriver{tag: c.Tag}
	}, gs.TagArg("${spring.luohua.redis}")).
		Name(redigoDriverName).
		Condition(gs.OnProperty("spring.luohua.redis"), enabled)
}

// tagAppLuohua is the static log tag luohua stamps on its own startup lines. A
// company adds its own semantic tags once, here — this is the log-tag
// vocabulary extension point.
var tagAppLuohua = log.RegisterAppTag("luohua", "")

// enabled is the master switch, and the one place it is read: the baseline is
// on unless spring.luohua.enabled is present and is not "true". The keyed bean
// capabilities (identity/i18n/redis) each arm on their own
// spring.luohua.<cap> prefix, so each of them is gated on it here as well —
// otherwise spring.luohua.enabled=false would silence only the apply()
// re-basing while the capability beans still assembled, contradicting the
// master switch's documented "apply none of the luohua baseline" contract.
var enabled = gs.OnProperty("spring.luohua.enabled").HavingValue("true").MatchIfMissing()

// apply runs each enabled capability through its public seam. Order matters
// only where one capability feeds another (propagation before observability,
// which reads the same context fields).
func apply(r gs.BeanProvider, c Config) error {
	// The load-test marker is luohua's convention when the config re-bases it:
	// it is contributed as the process's traffic.Propagator bean, which the
	// server / messaging / client starters inject. Registered unconditionally
	// when the key is set — that key IS the application's declaration — so an
	// application that also provides its own bean gets a duplicate-bean wiring
	// error instead of one of the two silently winning.
	p, err := loadTestPropagator(c.Propagate)
	if err != nil {
		return err
	}
	if p != nil {
		r.Provide(func() traffic.Propagator { return p }).Name("luohua.propagate")
	}
	if err := applyPropagate(c.Propagate); err != nil {
		return err
	}
	return applyObservability(c.Observability)
}

// redigoDriverName is the bean name of luohua's redigo Driver. starter-redigo
// registers its bundled DefaultDriver unconditionally and displaces nothing:
// a pool opts into luohua's assembly by naming this bean in its entry's
// ${driver} key (spring.redis.<name>.driver=luohua:redis).
const redigoDriverName = "luohua:redis"
