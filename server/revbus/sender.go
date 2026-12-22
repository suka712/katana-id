package revbus

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// sender publishes revocations in the background, for when the bus can't be
// reached at once.
type sender struct {
	publish func(context.Context, agenttoken.Revocation) error
	queue   chan agenttoken.Revocation
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
}

func newSender(publish func(context.Context, agenttoken.Revocation) error) *sender {
	s := &sender{publish: publish, queue: make(chan agenttoken.Revocation, 10000), stop: make(chan struct{}), done: make(chan struct{})}
	go s.run()
	return s
}

// Send publishes r in the background, retrying until the bus has it, in the
// order sent. It never blocks: it reports false if the queue is full, which
// only a long outage of the bus can cause.
func (s *sender) Send(r agenttoken.Revocation) bool {
	select {
	case s.queue <- r:
		return true
	default:
		slog.Error("revbus: queue full, revocation not sent; it goes out again on the next restart", "id", r.ID)
		return false
	}
}

// Close stops the background sender, giving queued revocations up to the
// context's deadline to go out.
func (s *sender) Close(ctx context.Context) {
	s.once.Do(func() { close(s.stop) })
	select {
	case <-s.done:
	case <-ctx.Done():
	}
}

func (s *sender) run() {
	defer close(s.done)
	for {
		select {
		case r := <-s.queue:
			s.deliver(r)
		case <-s.stop:
			for {
				select {
				case r := <-s.queue:
					s.deliver(r)
				default:
					return
				}
			}
		}
	}
}

func (s *sender) deliver(r agenttoken.Revocation) {
	wait := 50 * time.Millisecond
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := s.publish(ctx, r)
		cancel()
		if err == nil {
			return
		}
		if attempt == 1 || attempt%20 == 0 {
			slog.Warn("revbus: publish failed, retrying", "id", r.ID, "attempt", attempt, "err", err)
		}
		select {
		case <-time.After(wait):
		case <-s.stop:
			if attempt >= 3 {
				return // shutting down: the database still has it
			}
		}
		wait = min(wait*2, 5*time.Second)
	}
}
