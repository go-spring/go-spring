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

// assembly.go holds the direction-neutral construction helpers each
// direction's Driver composes: the shared ClientOptions/auth/TLS assembly, the
// dial, the startup connectivity probe and the runtime health probe. The
// Driver interface and its default implementation belong to producer and
// consumer — a company may replace either side independently — but neither side
// re-implements how a Pulsar client is assembled.

package common

import (
	"context"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
	"go-spring.org/stdlib/netutil"
)

// Options assembles the base ClientOptions: URL, operation/connection
// timeouts, TLS and authentication (mTLS preferred over token when both are
// configured). A direction's Driver may append its own options before dialing.
func Options(c ConnConfig) pulsar.ClientOptions {
	opts := pulsar.ClientOptions{
		URL:                        c.URL,
		OperationTimeout:           c.OperationTimeout,
		ConnectionTimeout:          c.ConnectionTimeout,
		TLSTrustCertsFilePath:      c.TLSTrustCertsFilePath,
		TLSCertificateFile:         c.TLSCertFile,
		TLSKeyFilePath:             c.TLSKeyFile,
		TLSAllowInsecureConnection: c.TLSAllowInsecure,
		TLSValidateHostname:        c.TLSValidateHostname,
	}

	// Authentication: prefer mTLS (cert+key) if both are set, else token.
	switch {
	case c.TLSCertFile != "" && c.TLSKeyFile != "":
		opts.Authentication = pulsar.NewAuthenticationTLS(c.TLSCertFile, c.TLSKeyFile)
	case c.Token != "" && c.TokenFromFile:
		opts.Authentication = pulsar.NewAuthenticationTokenFromFile(c.Token)
	case c.Token != "":
		opts.Authentication = pulsar.NewAuthenticationToken(c.Token)
	}
	return opts
}

// Dial gives a complete client: the base [Options], pulsar.NewClient and the
// construction logs. It does not probe. A custom driver composes it:
//
//	func (d CorpDriver) CreateProducerClient(ctx context.Context, name string, config PublisherConfig, rt *outbound.Runtime) (pulsar.Client, error) {
//		return common.Dial(ctx, name, config.ConnConfig)
//	}
func Dial(ctx context.Context, name string, c ConnConfig) (pulsar.Client, error) {
	displayURL := netutil.RedactURL(c.URL)
	log.Debug(ctx, log.TagAppDef, "creating pulsar client", func() []log.Field {
		return []log.Field{log.String("url", displayURL), log.String("name", name)}
	})
	cl, err := pulsar.NewClient(Options(c))
	if err != nil {
		err = netutil.RedactURLInError(err, c.URL)
		log.Error(ctx, log.TagAppDef, err, "pulsar: create client failed", log.String("url", displayURL), log.String("name", name))
		return nil, errutil.Explain(err, "failed to create pulsar client: %s", displayURL)
	}
	log.Info(ctx, log.TagAppDef, "create pulsar client success", log.String("url", displayURL), log.String("name", name))
	return cl, nil
}

// Probe is the optional startup probe (config Ping), run by the direction bean
// constructors AFTER the Driver has returned the complete client. A Driver only
// constructs, so the probe lives here, not in it. A lookup against
// HealthCheckTopic exercises address + auth + TLS without producing; on failure
// the just-built client is closed and the explained error is returned, so a
// broken broker never reaches first use.
//
// The SDK lookup takes no ctx, so the probe's budget stays the client's own
// operation timeout; that is why there is no ping-timeout key.
func Probe(ctx context.Context, name string, cl pulsar.Client, c ConnConfig) error {
	if !c.Ping {
		return nil
	}
	displayURL := netutil.RedactURL(c.URL)
	if _, err := cl.TopicPartitions(c.HealthCheckTopic); err != nil {
		err = netutil.RedactURLInError(err, c.URL)
		log.Error(ctx, log.TagAppDef, err, "pulsar: ping failed", log.String("url", displayURL), log.String("name", name), log.String("topic", c.HealthCheckTopic))
		cl.Close()
		return errutil.Explain(err, "pulsar broker probe failed on %s (topic=%s)", displayURL, c.HealthCheckTopic)
	}
	return nil
}

// Ping is the runtime health round trip: a partitioned-topic metadata lookup of
// topic — the cheapest call pulsar.Client exposes that forces a broker round
// trip. It is bounded by the caller's context; without a deadline one second is
// used, matching the other client starters.
//
// The SDK lookup takes no ctx, so a deadline cannot cancel the request itself:
// on timeout Ping returns and abandons the in-flight call, which the SDK's own
// operation timeout then bounds. The health actuator always supplies a
// deadline, so the normal path is bounded end to end.
func Ping(ctx context.Context, cl pulsar.Client, topic string) error {
	timeout := time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
		if timeout <= 0 {
			return ctx.Err()
		}
	}

	done := make(chan error, 1)
	goutil.Go(ctx, func(ctx context.Context) {
		_, err := cl.TopicPartitions(topic)
		done <- err
	}, goutil.InheritCancel)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errutil.Explain(nil, "pulsar: health probe timed out after %s (topic=%s)", timeout, topic)
	}
}
