// Package revbus carries agent token revocations from Katana to every
// verifier, over NATS JetStream.
//
// Every revocation goes into one stream, which keeps it only as long as a
// token it could refuse may still be alive (Retention). A verifier that
// starts, or loses its connection and comes back, reads the stream from the
// start, so it catches up on every revocation that still matters, then
// applies each new one as it arrives. Katana keeps the durable record in its
// database and publishes from it again after a restart; revocation ids make
// those repeats harmless.
package revbus

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

const (
	Stream  = "KATANA_REVOCATIONS"
	Subject = "katana.revocations"
	// Retention is how long the stream keeps a revocation: a token's whole
	// life plus the verifiers' leeway, with room for clock skew. It is also
	// the window in which the stream drops a repeated revocation id.
	Retention = 15 * time.Minute
)

// StreamOptions shape the stream when a publisher creates it.
type StreamOptions struct {
	Replicas int  // copies across a NATS cluster; default 1
	File     bool // keep it on disk, not only in memory
}

// Publisher puts revocations on the bus.
type Publisher struct {
	js    jetstream.JetStream
	queue chan agenttoken.Revocation
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
}

// NewPublisher creates or updates the stream and returns a publisher for it.
func NewPublisher(ctx context.Context, nc *nats.Conn, o StreamOptions) (*Publisher, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	cfg := jetstream.StreamConfig{
		Name:       Stream,
		Subjects:   []string{Subject},
		Storage:    jetstream.MemoryStorage,
		Replicas:   max(1, o.Replicas),
		MaxAge:     Retention,
		Duplicates: Retention,
		MaxBytes:   32 << 20, // ~100k revocations; the oldest go first if it fills
		Discard:    jetstream.DiscardOld,
	}
	if o.File {
		cfg.Storage = jetstream.FileStorage
	}
	if _, err := js.CreateOrUpdateStream(ctx, cfg); err != nil {
		return nil, err
	}
	p := &Publisher{js: js, queue: make(chan agenttoken.Revocation, 10000), stop: make(chan struct{}), done: make(chan struct{})}
	go p.run()
	return p, nil
}

// Publish sends r and waits until the stream has stored it. The stream drops
// an id it has already seen within Retention, so publishing again is safe.
func (p *Publisher) Publish(ctx context.Context, r agenttoken.Revocation) error {
	if r.ID == "" {
		return errors.New("revbus: a revocation needs an id")
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = p.js.Publish(ctx, Subject, data, jetstream.WithMsgID(r.ID))
	return err
}

// Send publishes r in the background, retrying until the stream has it, in
// the order sent. It never blocks: it reports false if the queue is full,
// which only a long outage of the bus can cause.
func (p *Publisher) Send(r agenttoken.Revocation) bool {
	select {
	case p.queue <- r:
		return true
	default:
		slog.Error("revbus: queue full, revocation not sent; it goes out again on the next restart", "id", r.ID)
		return false
	}
}

// Close stops the background sender, giving queued revocations up to the
// context's deadline to go out.
func (p *Publisher) Close(ctx context.Context) {
	p.once.Do(func() { close(p.stop) })
	select {
	case <-p.done:
	case <-ctx.Done():
	}
}

func (p *Publisher) run() {
	defer close(p.done)
	for {
		select {
		case r := <-p.queue:
			p.deliver(r)
		case <-p.stop:
			for {
				select {
				case r := <-p.queue:
					p.deliver(r)
				default:
					return
				}
			}
		}
	}
}

func (p *Publisher) deliver(r agenttoken.Revocation) {
	wait := 50 * time.Millisecond
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := p.Publish(ctx, r)
		cancel()
		if err == nil {
			return
		}
		if attempt == 1 || attempt%20 == 0 {
			slog.Warn("revbus: publish failed, retrying", "id", r.ID, "attempt", attempt, "err", err)
		}
		select {
		case <-time.After(wait):
		case <-p.stop:
			if attempt >= 3 {
				return // shutting down: the database still has it
			}
		}
		wait = min(wait*2, 5*time.Second)
	}
}

// Follower applies the bus's revocations to a verifier.
type Follower struct {
	nc        *nats.Conn
	ready     chan struct{}
	readyOnce sync.Once
	applied   atomic.Uint64
	downSince atomic.Int64 // Unix nanoseconds; 0 while connected
	cc        jetstream.ConsumeContext
}

// Follow applies every revocation in the stream to v, oldest first, then
// each new one as it arrives, until ctx ends. It waits for the stream to
// exist. onApply, if not nil, runs right after each revocation takes effect.
func Follow(ctx context.Context, nc *nats.Conn, v *agenttoken.Verifier, onApply func(agenttoken.Revocation)) (*Follower, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	f := &Follower{nc: nc, ready: make(chan struct{})}
	go f.watch(ctx)

	var stream jetstream.Stream
	for {
		stream, err = js.Stream(ctx, Stream)
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		select { // not there yet, or JetStream still starting
		case <-time.After(250 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	info, err := stream.Info(ctx)
	if err != nil {
		return nil, err
	}
	if info.State.Msgs == 0 {
		f.markReady()
	}
	cons, err := js.OrderedConsumer(ctx, Stream, jetstream.OrderedConsumerConfig{DeliverPolicy: jetstream.DeliverAllPolicy})
	if err != nil {
		return nil, err
	}
	f.cc, err = cons.Consume(func(m jetstream.Msg) {
		var r agenttoken.Revocation
		if err := json.Unmarshal(m.Data(), &r); err != nil {
			slog.Error("revbus: skipping a malformed revocation", "err", err)
		} else if err := v.Apply(r); err != nil {
			slog.Error("revbus: skipping a revocation", "id", r.ID, "err", err)
		} else {
			f.applied.Add(1)
			if onApply != nil {
				onApply(r)
			}
		}
		if meta, err := m.Metadata(); err == nil && meta.NumPending == 0 {
			f.markReady()
		}
	})
	if err != nil {
		return nil, err
	}
	go func() {
		<-ctx.Done()
		f.cc.Stop()
	}()
	// The stream may empty (its revocations age out) between the look above
	// and the consumer starting: then no message comes to say it caught up.
	go func() {
		for {
			select {
			case <-f.ready:
				return
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			if ci, err := cons.Info(ctx); err == nil && ci.NumPending == 0 && ci.Delivered.Consumer == 0 {
				f.markReady()
			}
		}
	}()
	return f, nil
}

// Ready is closed once the follower has applied every revocation that was in
// the stream when it started. A verifier shouldn't accept tokens before then.
func (f *Follower) Ready() <-chan struct{} { return f.ready }

// Applied counts the revocations applied so far.
func (f *Follower) Applied() uint64 { return f.applied.Load() }

// Down is how long the connection to the bus has been down; 0 while it is up.
// While it is down, revocations made meanwhile don't reach this verifier.
func (f *Follower) Down() time.Duration {
	since := f.downSince.Load()
	if since == 0 {
		return 0
	}
	return time.Since(time.Unix(0, since))
}

func (f *Follower) markReady() { f.readyOnce.Do(func() { close(f.ready) }) }

func (f *Follower) watch(ctx context.Context) {
	ch := f.nc.StatusChanged(nats.CONNECTED, nats.DISCONNECTED, nats.RECONNECTING, nats.CLOSED)
	if !f.nc.IsConnected() {
		f.downSince.Store(time.Now().UnixNano())
	}
	for {
		select {
		case <-ctx.Done():
			return
		case s, ok := <-ch:
			if !ok {
				return
			}
			if s == nats.CONNECTED {
				f.downSince.Store(0)
			} else {
				f.downSince.CompareAndSwap(0, time.Now().UnixNano())
			}
		}
	}
}
