package StarterMQTTConsumer

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/paho"
)

// slowSubackManager models a broker that withholds SUBACK, as autopaho sees
// it: a subscribe waits for the ack or for its ctx, and Disconnect, which
// waits for the connection loop to exit, cannot finish while a subscribe is
// still waiting.
type slowSubackManager struct {
	lifecycleManager

	mu            sync.Mutex
	waiting       int
	subscribes    int
	topics        []string
	unsubLive     bool // the last Unsubscribe got a ctx that was still alive
	unsubDeadline bool
}

func (f *slowSubackManager) Subscribe(ctx context.Context, s *paho.Subscribe) (*paho.Suback, error) {
	f.mu.Lock()
	f.waiting++
	f.subscribes++
	for _, sub := range s.Subscriptions {
		f.topics = append(f.topics, sub.Topic)
	}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.waiting--
		f.mu.Unlock()
	}()
	<-ctx.Done()
	return nil, ctx.Err()
}

func (f *slowSubackManager) Unsubscribe(ctx context.Context, u *paho.Unsubscribe) (*paho.Unsuback, error) {
	_, hasDeadline := ctx.Deadline()
	f.mu.Lock()
	f.unsubLive = ctx.Err() == nil
	f.unsubDeadline = hasDeadline
	f.mu.Unlock()
	return f.lifecycleManager.Unsubscribe(ctx, u)
}

func (f *slowSubackManager) Disconnect(ctx context.Context) error {
	for {
		f.mu.Lock()
		waiting := f.waiting
		f.mu.Unlock()
		if waiting == 0 {
			return f.lifecycleManager.Disconnect(ctx)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
}

func (f *slowSubackManager) snapshot() (waiting, subscribes int, topics []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.waiting, f.subscribes, append([]string(nil), f.topics...)
}

// eventually polls cond for up to two seconds.
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(time.Millisecond)
	}
}

func newSubscribedConsumer(m *slowSubackManager) *Consumer {
	c := &Consumer{
		ConsumerConn: connWith(m),
		topics:       []string{"sensors/temp"},
		group:        "workers",
	}
	c.subs = map[string]string{"sensors/temp": "$share/workers/sensors/temp"}
	c.subscribed = []string{"sensors/temp"}
	// Run is what assigns the loop cancel; these tests drive Stop without Run.
	c.cancel = func() {}
	return c
}

// TestReconnectRestoreDoesNotBlockStop pins that a reconnect's subscription
// restore never runs on autopaho's connection loop: a broker withholding
// SUBACK must not keep Stop from disconnecting.
func TestReconnectRestoreDoesNotBlockStop(t *testing.T) {
	m := &slowSubackManager{}
	c := newSubscribedConsumer(m)
	c.setHandlers(nil, c.resubscribe)

	// autopaho calls the reconnect hook on its connection loop.
	go c.reconnected()
	eventually(t, func() bool { _, subscribes, _ := m.snapshot(); return subscribes == 1 })

	start := time.Now()
	err := c.Stop(context.Background())
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("Stop took %s: the restore still held the connection loop", elapsed)
	}

	// Close released the restore and let no further subscribe out.
	time.Sleep(10 * time.Millisecond)
	waiting, subscribes, _ := m.snapshot()
	if waiting != 0 || subscribes != 1 {
		t.Fatalf("after Stop: %d restores waiting, %d subscribes; want 0 and 1", waiting, subscribes)
	}
}

// TestReconnectResubscribes pins that the restore still reaches the broker
// after a reconnect, with the subscription string the registry holds.
func TestReconnectResubscribes(t *testing.T) {
	m := &slowSubackManager{}
	c := newSubscribedConsumer(m)
	c.setHandlers(nil, c.resubscribe)

	c.reconnected()
	eventually(t, func() bool {
		_, _, topics := m.snapshot()
		return len(topics) == 1 && topics[0] == "$share/workers/sensors/temp"
	})
	_ = c.Stop(context.Background())
}

// TestUnsubscribeCarriesDeadline pins that the teardown's UNSUBSCRIBE is
// bounded like a SUBSCRIBE: paho waits for UNSUBACK only as long as its ctx.
func TestUnsubscribeCarriesDeadline(t *testing.T) {
	m := &slowSubackManager{}
	c := newSubscribedConsumer(m)
	if err := c.removeSubscription(context.Background(), "sensors/temp"); err != nil {
		t.Fatalf("removeSubscription: %v", err)
	}
	m.mu.Lock()
	live, deadline := m.unsubLive, m.unsubDeadline
	m.mu.Unlock()
	if !live || !deadline {
		t.Fatalf("Unsubscribe ctx live=%v deadline=%v, want a live ctx with a deadline", live, deadline)
	}
}
