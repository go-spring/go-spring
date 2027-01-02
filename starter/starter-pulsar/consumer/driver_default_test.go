package StarterPulsarConsumer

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
		m, err := conf.BindByBackend[ConsumerConfig](p, "${spring.messaging.consumer}", "pulsar")
		assert.Error(t, err).Nil()
		return m
	}

	m := bind(map[string]string{
		"spring.pulsar.consumer.default-driver":   "corp",
		"spring.messaging.consumer.main.backend":  "pulsar",
		"spring.messaging.consumer.main.url":      "x",
		"spring.messaging.consumer.main.group":    "g",
		"spring.messaging.consumer.main.topics":   "t",
		"spring.messaging.consumer.other.backend": "pulsar",
		"spring.messaging.consumer.other.url":     "x",
		"spring.messaging.consumer.other.driver":  "own",
		"spring.messaging.consumer.other.group":   "g",
		"spring.messaging.consumer.other.topics":  "t",
	})
	assert.That(t, m["main"].Driver).Equal("corp") // inherited
	assert.That(t, m["other"].Driver).Equal("own") // own key wins
	assert.That(t, len(m)).Equal(2)

	assert.That(t, bind(map[string]string{"spring.pulsar.consumer.default-driver": "corp"})).Equal(map[string]ConsumerConfig{})
}

func TestConnConfigValidateRejectsOneSidedTLS(t *testing.T) {
	bind := func(extra map[string]string) error {
		data := map[string]string{
			"spring.messaging.consumer.main.backend": "pulsar",
			"spring.messaging.consumer.main.url":     "pulsar://127.0.0.1:6650",
			"spring.messaging.consumer.main.group":   "g",
			"spring.messaging.consumer.main.topics":  "t",
		}
		for k, v := range extra {
			data["spring.messaging.consumer.main."+k] = v
		}
		_, err := conf.BindByBackend[ConsumerConfig](flatten.NewProperties(data), "${spring.messaging.consumer}", "pulsar")
		return err
	}

	assert.Error(t, bind(map[string]string{"tls-cert-file": "client.crt"})).NotNil()
	assert.Error(t, bind(map[string]string{"tls-key-file": "client.key"})).NotNil()
	assert.Error(t, bind(map[string]string{"token-from-file": "true"})).NotNil()
	assert.Error(t, bind(map[string]string{
		"tls-cert-file":   "client.crt",
		"tls-key-file":    "client.key",
		"token":           "tokens.txt",
		"token-from-file": "true",
	})).Nil()
}
