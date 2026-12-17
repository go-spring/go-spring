package StarterRedigo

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
	bind := func(data map[string]string) map[string]Config {
		p := flatten.NewPropertiesStorage(flatten.NewProperties(data))
		m, err := conf.BindByBackend[Config](p, "${spring.redis}", "redigo")
		assert.Error(t, err).Nil()
		return m
	}

	m := bind(map[string]string{
		"spring.redigo.default-driver": "corp",
		"spring.redis.main.backend":    "redigo",
		"spring.redis.main.addr":       "a:6379",
		"spring.redis.other.backend":   "redigo",
		"spring.redis.other.addr":      "a:6379",
		"spring.redis.other.driver":    "own",
	})
	assert.That(t, m["main"].Driver).Equal("corp") // inherited
	assert.That(t, m["other"].Driver).Equal("own") // own key wins
	assert.That(t, len(m)).Equal(2)

	assert.That(t, bind(map[string]string{"spring.redigo.default-driver": "corp"})).Equal(map[string]Config{})
}
