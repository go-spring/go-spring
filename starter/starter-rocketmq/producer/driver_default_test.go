package StarterRocketMQProducer

import (
	"reflect"
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/starter-rocketmq/common"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriver pins the backend's family-level key: it is never an entry,
// an entry without its own driver inherits it, an entry's own driver wins, and
// it alone (no entries) is legal — a baseline may set it for every app.
func TestDefaultDriver(t *testing.T) {
	bind := func(data map[string]string) map[string]PublisherConfig {
		p := flatten.NewProperties(data)
		m, err := conf.BindByBackend[PublisherConfig](p, "${spring.messaging.publisher}", "rocketmq")
		assert.Error(t, err).Nil()
		return m
	}

	m := bind(map[string]string{
		"spring.rocketmq.producer.default-driver":       "corp",
		"spring.messaging.publisher.main.backend":       "rocketmq",
		"spring.messaging.publisher.main.name-servers":  "x",
		"spring.messaging.publisher.other.backend":      "rocketmq",
		"spring.messaging.publisher.other.name-servers": "x",
		"spring.messaging.publisher.other.driver":       "own",
	})
	assert.That(t, m["main"].Driver).Equal("corp") // inherited
	assert.That(t, m["other"].Driver).Equal("own") // own key wins
	assert.That(t, len(m)).Equal(2)

	assert.That(t, bind(map[string]string{"spring.rocketmq.producer.default-driver": "corp"})).Equal(map[string]PublisherConfig{})
}

// TestProducerOptionsPinSDKRetry pins the SDK retry default: WithRetry must be
// set to 0, otherwise the SDK's own default (3) re-sends every failed publish
// behind the governance layer's back. The option target is unexported in the
// SDK, so the applied options are inspected reflectively.
func TestProducerOptionsPinSDKRetry(t *testing.T) {
	opts := DefaultDriver{}.ProducerOptions(common.ConnConfig{NameServers: []string{"127.0.0.1:9876"}})
	target := reflect.New(reflect.TypeOf(opts[0]).In(0).Elem())
	for _, opt := range opts {
		reflect.ValueOf(opt).Call([]reflect.Value{target})
	}
	if got := target.Elem().FieldByName("RetryTimes").Int(); got != 0 {
		t.Fatalf("SDK RetryTimes = %d, want 0 (retries belong to governance)", got)
	}
}
