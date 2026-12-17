package StarterKafkaProducer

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
	bind := func(data map[string]string) map[string]PublisherConfig {
		p := flatten.NewPropertiesStorage(flatten.NewProperties(data))
		m, err := conf.BindByBackend[PublisherConfig](p, "${spring.messaging.publisher}", "kafka")
		assert.Error(t, err).Nil()
		return m
	}

	m := bind(map[string]string{
		"spring.kafka.producer.default-driver":       "corp",
		"spring.messaging.publisher.main.backend":    "kafka",
		"spring.messaging.publisher.main.brokers":    "a:9092",
		"spring.messaging.publisher.other.backend":   "kafka",
		"spring.messaging.publisher.other.brokers":   "a:9092",
		"spring.messaging.publisher.other.driver":    "own",
		"spring.messaging.publisher.foreign.backend": "rocketmq", // another backend's entry: not claimed
	})
	assert.That(t, m["main"].Driver).Equal("corp") // inherited
	assert.That(t, m["other"].Driver).Equal("own") // own key wins
	assert.That(t, len(m)).Equal(2)

	assert.That(t, bind(map[string]string{"spring.kafka.producer.default-driver": "corp"})).Equal(map[string]PublisherConfig{})
}
