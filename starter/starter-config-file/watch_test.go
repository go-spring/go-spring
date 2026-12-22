package StarterConfigFile

import (
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"go-spring.org/stdlib/testing/assert"
)

// TestSettleCoalescesBurst proves the events of one update are collapsed into
// their last one before the refresh runs.
func TestSettleCoalescesBurst(t *testing.T) {
	events := make(chan fsnotify.Event, 3)
	events <- fsnotify.Event{Name: "mount/..123", Op: fsnotify.Create}
	events <- fsnotify.Event{Name: "mount/..data_tmp", Op: fsnotify.Create}
	events <- fsnotify.Event{Name: "mount/..data", Op: fsnotify.Create}

	start := time.Now()
	last := settle(events, <-events)
	assert.String(t, last.Name).Equal("mount/..data")
	assert.That(t, time.Since(start) >= settleDelay).Equal(true)
	assert.Number(t, len(events)).Equal(0)
}

// TestSettleReturnsFirstWhenAlone proves a single event is refreshed after one
// quiet settleDelay.
func TestSettleReturnsFirstWhenAlone(t *testing.T) {
	events := make(chan fsnotify.Event, 1)
	first := fsnotify.Event{Name: "app.yaml", Op: fsnotify.Write}
	assert.That(t, settle(events, first)).Equal(first)
}
