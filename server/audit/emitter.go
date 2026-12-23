package audit

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// EmitterOptions configure an Emitter.
type EmitterOptions struct {
	// Node names where events come from, such as a host or pod name.
	// Letters, digits, - and _ only. The emitter adds its start time
	// (Emitter.Node), so a restarted process never reuses the batch ids or
	// event numbers of the one before it.
	Node string
	// BatchBytes is the size at which a buffer is published. Default 64 KiB.
	BatchBytes int
	// FlushEvery publishes every non-empty buffer at least this often, which
	// bounds how stale the audit log is when traffic is light. Default 100 ms.
	FlushEvery time.Duration
	// QueueBatches is how many full batches may wait for the stream (for
	// example while it is unreachable) before new ones are dropped and
	// counted. Default 1024, 64 MiB at the default batch size.
	QueueBatches int
	// Publishers is how many batches go to the stream at once. Default 4.
	Publishers int
}

// Stats count an emitter's events.
type Stats struct {
	Emitted   uint64 // events handed to Emit
	Published uint64 // events the stream has stored
	Dropped   uint64 // events dropped because the queue was full
	Batches   uint64 // batches the stream has stored
	Retries   uint64 // publish attempts that failed and were tried again
}

// Emitter publishes events to the audit stream. Emit never blocks on the
// network; it is safe for concurrent use.
type Emitter struct {
	send    sendFunc
	o       EmitterOptions
	subject string
	hdr     int
	shards  []shard
	queue   chan *buffer
	pool    sync.Pool
	batchNo atomic.Uint64

	published, dropped, batches, retries atomic.Uint64

	stop     chan struct{}
	flushed  chan struct{}
	pubDone  sync.WaitGroup
	closeOne sync.Once
}

// sendFunc puts one batch on the stream. traces go in its header.
type sendFunc func(ctx context.Context, subject string, data []byte, id string, traces []string) error

// A shard is one buffer and its lock. Emit picks one at random, so cores
// rarely meet on the same lock, and each numbers its own events: shard i of
// n gives out i+1, i+1+n, i+1+2n, ..., unique across the emitter without a
// counter every core would fight over.
type shard struct {
	mu      sync.Mutex
	buf     *buffer
	emitted uint64
	_       [40]byte // keep shards on separate cache lines
}

type buffer struct {
	b     []byte
	count uint32
	base  int64
	// traces are the batch's sampled events, up to maxTraces.
	traces []traced
}

// NewEmitter creates the stream if needed and starts publishing.
func NewEmitter(ctx context.Context, js jetstream.JetStream, o EmitterOptions, so StreamOptions) (*Emitter, error) {
	if o.Node == "" {
		return nil, errors.New("audit: an emitter needs a node name")
	}
	for _, r := range o.Node {
		if !(r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return nil, errors.New("audit: node names use letters, digits, - and _ only")
		}
	}
	if o.BatchBytes == 0 {
		o.BatchBytes = 64 << 10
	}
	if o.FlushEvery == 0 {
		o.FlushEvery = 100 * time.Millisecond
	}
	if o.QueueBatches == 0 {
		o.QueueBatches = 1024
	}
	if o.Publishers == 0 {
		o.Publishers = 4
	}
	if err := EnsureStream(ctx, js, so); err != nil {
		return nil, err
	}
	return newEmitter(o, func(ctx context.Context, subject string, data []byte, id string, traces []string) error {
		msg := &nats.Msg{Subject: subject, Data: data}
		if len(traces) > 0 {
			msg.Header = nats.Header{traceHeader: traces}
		}
		_, err := js.PublishMsg(ctx, msg, jetstream.WithMsgID(id))
		return err
	}), nil
}

func newEmitter(o EmitterOptions, send sendFunc) *Emitter {
	o.Node += "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	e := &Emitter{
		send: send, o: o, subject: "katana.audit." + o.Node, hdr: headerLen(o.Node),
		shards: make([]shard, max(16, 4*runtime.GOMAXPROCS(0))), queue: make(chan *buffer, o.QueueBatches),
		stop: make(chan struct{}), flushed: make(chan struct{}),
	}
	e.pool.New = func() any { return &buffer{b: make([]byte, 0, o.BatchBytes+4<<10)} }
	go e.flushLoop()
	for range o.Publishers {
		e.pubDone.Add(1)
		go e.publishLoop()
	}
	return e
}

// Emit records e. It returns at once: the event goes out with the next batch.
func (em *Emitter) Emit(e Event) {
	t := e.Time
	if t.IsZero() {
		t = time.Now()
	}
	micros := t.UnixMicro()
	i := rand.N(len(em.shards)) // the runtime's per-thread generator: no shared state
	s := &em.shards[i]
	s.mu.Lock()
	seq := uint64(i) + 1 + s.emitted*uint64(len(em.shards))
	s.emitted++
	if s.buf == nil {
		s.buf = em.pool.Get().(*buffer)
		s.buf.b = s.buf.b[:em.hdr]
		s.buf.count, s.buf.base, s.buf.traces = 0, micros, s.buf.traces[:0]
	}
	s.buf.b = appendEvent(s.buf.b, seq, micros, s.buf.base, &e)
	s.buf.count++
	if e.Trace != "" && len(s.buf.traces) < maxTraces {
		s.buf.traces = append(s.buf.traces, traced{e.Trace, t})
	}
	var full *buffer
	if len(s.buf.b) >= em.o.BatchBytes {
		full, s.buf = s.buf, nil
	}
	s.mu.Unlock()
	if full != nil {
		em.enqueue(full)
	}
}

// Node is the name this emitter's events carry: the node it was given and
// its start time.
func (em *Emitter) Node() string { return em.o.Node }

// Stats returns the counts so far.
func (em *Emitter) Stats() Stats {
	var emitted uint64
	for i := range em.shards {
		s := &em.shards[i]
		s.mu.Lock()
		emitted += s.emitted
		s.mu.Unlock()
	}
	return Stats{
		Emitted: emitted, Published: em.published.Load(), Dropped: em.dropped.Load(),
		Batches: em.batches.Load(), Retries: em.retries.Load(),
	}
}

// Close publishes what is buffered and waits for it, until ctx ends. Events
// emitted after Close are not published.
func (em *Emitter) Close(ctx context.Context) Stats {
	em.closeOne.Do(func() { close(em.stop) })
	<-em.flushed
	done := make(chan struct{})
	go func() { em.pubDone.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	return em.Stats()
}

func (em *Emitter) enqueue(b *buffer) {
	select {
	case em.queue <- b:
	default:
		em.dropped.Add(uint64(b.count))
		em.pool.Put(b)
	}
}

func (em *Emitter) flushAll() {
	for i := range em.shards {
		s := &em.shards[i]
		s.mu.Lock()
		b := s.buf
		s.buf = nil
		s.mu.Unlock()
		if b != nil {
			em.enqueue(b)
		}
	}
}

func (em *Emitter) flushLoop() {
	t := time.NewTicker(em.o.FlushEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			em.flushAll()
		case <-em.stop:
			em.flushAll()
			close(em.flushed)
			return
		}
	}
}

func (em *Emitter) publishLoop() {
	defer em.pubDone.Done()
	for {
		select {
		case b := <-em.queue:
			em.publish(b)
		case <-em.flushed: // after Close's last flush: drain, then stop
			for {
				select {
				case b := <-em.queue:
					em.publish(b)
				default:
					return
				}
			}
		}
	}
}

func (em *Emitter) publish(b *buffer) {
	putHeader(b.b, em.o.Node, b.count, b.base)
	id := em.o.Node + "-" + strconv.FormatUint(em.batchNo.Add(1), 10)
	spans, parents := startPublish(b.traces, id, b.count)
	endPublish(spans, em.deliver(b, id, parents))
	em.pool.Put(b)
}

// deliver publishes one batch until the stream has stored it. Once Close is
// called it gives up after a few tries, counts the batch as dropped and
// returns why.
func (em *Emitter) deliver(b *buffer, id string, traces []string) error {
	wait := 20 * time.Millisecond
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := em.send(ctx, em.subject, b.b, id, traces)
		cancel()
		if err == nil {
			em.published.Add(uint64(b.count))
			em.batches.Add(1)
			return nil
		}
		em.retries.Add(1)
		select {
		case <-em.stop:
			if attempt >= 3 {
				slog.Error("audit: dropped a batch", "events", b.count, "err", err)
				em.dropped.Add(uint64(b.count))
				return err
			}
		default:
		}
		if attempt == 1 || attempt%50 == 0 {
			slog.Warn("audit: publish failed, retrying", "attempt", attempt, "err", err)
		}
		time.Sleep(wait)
		wait = min(wait*2, 2*time.Second)
	}
}
