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

// messaging.go holds every conversion between the broker-neutral
// [messaging.Message] and MQTT 5: the envelope <-> paho.Publish mapping, the
// user-property carrier that trace context and the load-test marker ride on,
// and the QoS/header conventions the two directions share.

package StarterMQTT

import (
	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/cloud/messaging"
)

// defaultQoS is the MQTT quality-of-service level the driver publishes and
// subscribes with. Level 1 (at-least-once) gives reliable delivery without the
// overhead of the QoS 2 handshake; use the raw client bean when a topic needs a
// different level.
const defaultQoS byte = 1

// headerMsgKey carries the envelope's ordering key across MQTT: MQTT has no key
// concept, so the driver round-trips msg.Key through a reserved user property
// and restores it on consume rather than exposing it as an application header.
const headerMsgKey = "x-msg-key"

// userCarrier adapts MQTT 5 user properties to the OTel TextMapCarrier (inject
// / extract) and to propagate.Carrier (the load-test marker). A view: Set
// writes through.
type userCarrier struct{ props *paho.PublishProperties }

func (c userCarrier) Get(key string) string {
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

func (c userCarrier) Values(key string) []string {
	if v := c.Get(key); v != "" {
		return []string{v}
	}
	return nil
}

func (c userCarrier) Keys() []string {
	if c.props == nil {
		return nil
	}
	keys := make([]string, 0, len(c.props.User))
	for _, p := range c.props.User {
		keys = append(keys, p.Key)
	}
	return keys
}

func (c userCarrier) Set(key, value string) {
	for i := range c.props.User {
		if c.props.User[i].Key == key {
			c.props.User[i].Value = value
			return
		}
	}
	c.props.User = append(c.props.User, paho.UserProperty{Key: key, Value: value})
}

// toPublish encodes an envelope into a paho Publish: the envelope headers and
// the ordering key become user properties, and the driver's default QoS
// applies.
func toPublish(topic string, msg *messaging.Message) *paho.Publish {
	props := &paho.PublishProperties{}
	user := userCarrier{props}
	for k, v := range msg.Headers {
		user.Set(k, v)
	}
	if msg.Key != "" {
		user.Set(headerMsgKey, msg.Key)
	}
	return &paho.Publish{
		Topic:      topic,
		QoS:        defaultQoS,
		Payload:    msg.Payload,
		Properties: props,
	}
}

// fromPublish builds a messaging.Message from a delivered MQTT 5 publish: user
// properties become headers, and the reserved key property is lifted back into
// Message.Key.
func fromPublish(p *paho.Publish) *messaging.Message {
	m := &messaging.Message{Payload: p.Payload}
	if p.Properties == nil || len(p.Properties.User) == 0 {
		return m
	}
	headers := make(map[string]string, len(p.Properties.User))
	for _, kv := range p.Properties.User {
		headers[kv.Key] = kv.Value
	}
	if key, ok := headers[headerMsgKey]; ok {
		m.Key = key
		delete(headers, headerMsgKey)
	}
	m.Headers = headers
	return m
}
