package StarterS3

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
		p := flatten.WithoutMapKeys(flatten.NewPropertiesStorage(flatten.NewProperties(data)), "spring.s3", []string{"default-driver"})
		m := map[string]Config{}
		err := conf.BindEach(p, "${spring.s3:=}", func(name string, c Config) error {
			m[name] = c
			return nil
		})
		assert.Error(t, err).Nil()
		return m
	}

	m := bind(map[string]string{
		"spring.s3.default-driver":          "corp",
		"spring.s3.main.endpoint":           "http://localhost:9000",
		"spring.s3.main.access-key-id":      "ak",
		"spring.s3.main.secret-access-key":  "sk",
		"spring.s3.other.driver":            "own",
		"spring.s3.other.endpoint":          "http://localhost:9000",
		"spring.s3.other.access-key-id":     "ak",
		"spring.s3.other.secret-access-key": "sk",
	})
	assert.That(t, m["main"].Driver).Equal("corp") // inherited
	assert.That(t, m["other"].Driver).Equal("own") // own key wins

	assert.That(t, bind(map[string]string{"spring.s3.default-driver": "corp"})).Equal(map[string]Config{})
}
