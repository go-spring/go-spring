package StarterMQTTConsumer

import (
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriver pins the backend's family-level key: it is never an entry,
// an entry without its own driver inherits it, an entry's own driver wins, and
// it alone (no entries) is legal — a baseline may set it for every app.
func TestDefaultDriver(t *testing.T) {
	bind := func(data map[string]string) map[string]ConsumerConfig {
		p := flatten.NewProperties(data)
		m, err := conf.BindByBackend[ConsumerConfig](p, "${spring.messaging.consumer}", "mqtt")
		assert.Error(t, err).Nil()
		return m
	}

	m := bind(map[string]string{
		"spring.mqtt.consumer.default-driver":     "corp",
		"spring.messaging.consumer.main.backend":  "mqtt",
		"spring.messaging.consumer.main.broker":   "x",
		"spring.messaging.consumer.main.topics":   "t",
		"spring.messaging.consumer.other.backend": "mqtt",
		"spring.messaging.consumer.other.broker":  "x",
		"spring.messaging.consumer.other.driver":  "own",
		"spring.messaging.consumer.other.topics":  "t",
	})
	assert.That(t, m["main"].Driver).Equal("corp") // inherited
	assert.That(t, m["other"].Driver).Equal("own") // own key wins
	assert.That(t, len(m)).Equal(2)

	assert.That(t, bind(map[string]string{"spring.mqtt.consumer.default-driver": "corp"})).Equal(map[string]ConsumerConfig{})
}

func TestGroupBindingRejectsSlash(t *testing.T) {
	p := flatten.NewProperties(map[string]string{
		"spring.messaging.consumer.main.backend": "mqtt",
		"spring.messaging.consumer.main.broker":  "x",
		"spring.messaging.consumer.main.topics":  "t",
		"spring.messaging.consumer.main.group":   "a/b",
	})
	if _, err := conf.BindByBackend[ConsumerConfig](p, "${spring.messaging.consumer}", "mqtt"); err == nil {
		t.Fatal("binding accepted a group containing '/'")
	}

	p = flatten.NewProperties(map[string]string{
		"spring.messaging.consumer.main.backend": "mqtt",
		"spring.messaging.consumer.main.broker":  "x",
		"spring.messaging.consumer.main.topics":  "t",
		"spring.messaging.consumer.main.group":   "workers",
	})
	if _, err := conf.BindByBackend[ConsumerConfig](p, "${spring.messaging.consumer}", "mqtt"); err != nil {
		t.Fatalf("binding rejected a plain group: %v", err)
	}
}
