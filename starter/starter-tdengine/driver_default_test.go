package StarterTDengine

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
		p := flatten.WithoutMapKeys(flatten.NewPropertiesStorage(flatten.NewProperties(data)), "spring.tdengine", []string{"default-driver"})
		m := map[string]Config{}
		err := conf.BindEach(p, "${spring.tdengine:=}", func(name string, c Config) error {
			m[name] = c
			return nil
		})
		assert.Error(t, err).Nil()
		return m
	}

	m := bind(map[string]string{
		"spring.tdengine.default-driver": "corp",
		"spring.tdengine.main.dsn":       "root:taosdata@http(tdengine:6041)/",
		"spring.tdengine.other.driver":   "own",
		"spring.tdengine.other.dsn":      "root:taosdata@http(tdengine:6041)/",
	})
	assert.That(t, m["main"].Driver).Equal("corp") // inherited
	assert.That(t, m["other"].Driver).Equal("own") // own key wins

	assert.That(t, bind(map[string]string{"spring.tdengine.default-driver": "corp"})).Equal(map[string]Config{})
}
