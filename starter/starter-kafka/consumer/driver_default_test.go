package StarterKafkaConsumer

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
		p := flatten.NewPropertiesStorage(flatten.NewProperties(data))
		m, err := conf.BindByBackend[ConsumerConfig](p, "${spring.messaging.consumer}", "kafka")
		assert.Error(t, err).Nil()
		return m
	}

	m := bind(map[string]string{
		"spring.kafka.consumer.default-driver":      "corp",
		"spring.messaging.consumer.main.backend":    "kafka",
		"spring.messaging.consumer.main.brokers":    "a:9092",
		"spring.messaging.consumer.main.group":      "g",
		"spring.messaging.consumer.main.topics":     "t",
		"spring.messaging.consumer.other.backend":   "kafka",
		"spring.messaging.consumer.other.brokers":   "a:9092",
		"spring.messaging.consumer.other.group":     "g",
		"spring.messaging.consumer.other.topics":    "t",
		"spring.messaging.consumer.other.driver":    "own",
		"spring.messaging.consumer.foreign.backend": "rocketmq", // another backend's entry: not claimed
	})
	assert.That(t, m["main"].Driver).Equal("corp") // inherited
	assert.That(t, m["other"].Driver).Equal("own") // own key wins
	assert.That(t, len(m)).Equal(2)

	assert.That(t, bind(map[string]string{"spring.kafka.consumer.default-driver": "corp"})).Equal(map[string]ConsumerConfig{})
}
