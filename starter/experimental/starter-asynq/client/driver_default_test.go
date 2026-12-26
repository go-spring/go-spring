package StarterAsynqClient

import (
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriver pins the family-level key: it is never an entry, an entry
// without its own driver inherits it, an entry's own driver wins, and it alone
// (no entries) is legal — a baseline may set it for every app.
func TestDefaultDriver(t *testing.T) {
	bind := func(data map[string]string) map[string]Config {
		p := flatten.WithoutMapKeys(flatten.NewProperties(data), "spring.asynq.client", []string{"default-driver"})
		m := map[string]Config{}
		err := conf.BindEach(p, "${spring.asynq.client}", func(name string, c Config) error {
			m[name] = c
			return nil
		})
		assert.Error(t, err).Nil()
		return m
	}

	m := bind(map[string]string{
		"spring.asynq.client.default-driver": "corp",
		"spring.asynq.client.main.addr":      "redis://localhost:6379",
		"spring.asynq.client.other.driver":   "own",
		"spring.asynq.client.other.addr":     "redis://localhost:6379",
	})
	assert.That(t, m["main"].Driver).Equal("corp") // inherited
	assert.That(t, m["other"].Driver).Equal("own") // own key wins

	assert.That(t, bind(map[string]string{"spring.asynq.client.default-driver": "corp"})).Equal(map[string]Config{})
}
