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

// record.go holds what both directions share about a message: the
// user-property carrier that trace context and the load-test marker ride on,
// the ordering-key and QoS conventions, and the identity values (system name,
// access tag, service label) they declare. The direction beans themselves live
// in producer and consumer.

package common

import (
	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/log"
	"go-spring.org/stdlib/netutil"
)

// System is the messaging.system value every operation declares.
const System = "mqtt"

// AccessTag is the log tag the access lines of both directions carry.
var AccessTag = log.RegisterAppTag("mqtt", "access")

// ServiceLabel fixes the governance label a broker URL scopes limiter/breaker
// state by, falling back to the redacted broker URL.
func ServiceLabel(broker string) string {
	return label.ServiceLabel("mqtt", netutil.RedactURL(broker))
}

// DefaultQoS is the MQTT quality-of-service level the driver publishes and
// subscribes with. Level 1 (at-least-once) gives reliable delivery without the
// overhead of the QoS 2 handshake; use the raw client bean when a topic needs a
// different level.
const DefaultQoS byte = 1

// HeaderMsgKey carries the envelope's ordering key across MQTT: MQTT has no key
// concept, so the driver round-trips msg.Key through a reserved user property
// and restores it on consume rather than exposing it as an application header.
const HeaderMsgKey = "x-msg-key"

// UserCarrier adapts MQTT 5 user properties to the OTel TextMapCarrier (inject
// / extract) and to propagate.Carrier (the load-test marker). A view: Set
// writes through. [NewUserCarrier] is its construction seam.
type UserCarrier struct{ props *paho.PublishProperties }

// NewUserCarrier wraps props as a carrier. A nil props pointer is a valid
// read-only view: Get/Keys/Values return empty instead of panicking.
func NewUserCarrier(props *paho.PublishProperties) UserCarrier { return UserCarrier{props: props} }

func (c UserCarrier) Get(key string) string {
	if c.props == nil {
		return ""
	}
	for _, p := range c.props.User {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

func (c UserCarrier) Values(key string) []string {
	if v := c.Get(key); v != "" {
		return []string{v}
	}
	return nil
}

func (c UserCarrier) Keys() []string {
	if c.props == nil {
		return nil
	}
	keys := make([]string, 0, len(c.props.User))
	for _, p := range c.props.User {
		keys = append(keys, p.Key)
	}
	return keys
}

func (c UserCarrier) Set(key, value string) {
	for i := range c.props.User {
		if c.props.User[i].Key == key {
			c.props.User[i].Value = value
			return
		}
	}
	c.props.User = append(c.props.User, paho.UserProperty{Key: key, Value: value})
}
