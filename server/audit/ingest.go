package audit

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// IngesterOptions configure an Ingester.
type IngesterOptions struct {
	// FlushRows is how many events go into one insert. Default 500,000:
	// ClickHouse prefers few large inserts to many small ones, and every
	// insert is a part it later merges.
	FlushRows int
	// FlushEvery bounds how long an event waits for its insert. Default 1 s.
	FlushEvery time.Duration
	// AckWait is how long the stream waits for a batch's acknowledgement
	// before delivering it again. Default 2 minutes.
	AckWait time.Duration
	// Inserters is how many inserts run at once. Default 2: on one
	// ClickHouse server, one insert stream tops out near half a million
	// events a second (Dec 2026, a Mac), so two leave headroom.
	Inserters int
}

// IngestStats count an ingester's work.
type IngestStats struct {
	Events     uint64 // events stored
	Batches    uint64 // batches stored
	Inserts    uint64 // inserts into ClickHouse
	Retries    uint64 // inserts that failed and were tried again
	Skipped    uint64 // deliveries of batches already stored, acknowledged again
	BadBatches uint64 // batches that couldn't be read, and were dropped
	BadEvents  uint64 // events of an unknown kind, dropped
	// InsertNanos is time spent in inserts that succeeded; ReadNanos time
	// spent reading and encoding batches. Each over Events gives the cost
	// per event of that half of the pipeline.
	InsertNanos uint64
	ReadNanos   uint64
}

// Ingester moves batches from the audit stream into ClickHouse. Run one per
// stream.
//
// The stream may deliver a batch more than once and out of order: when an
// acknowledgement is lost, or a delivery outlives its pull request and comes
// again after the ack wait. So the ingester trusts no ordering. It tracks
// each batch by its stream sequence: those on their way to ClickHouse (a
// repeat delivery is held and acknowledged with them), and those stored but
// not yet below the consumer's acknowledgement floor (a repeat is
// acknowledged, not stored again). After a restart it asks ClickHouse which
// batches above the floor it already holds, by stream_id and stream_seq.
type Ingester struct {
	cons     jetstream.Consumer
	ch       *ClickHouse
	o        IngesterOptions
	streamID uint64 // when the stream was created, in unix ns

	mu       sync.Mutex
	inflight map[uint64][]jetstream.Msg // read, not yet stored: repeat deliveries
	stored   map[uint64]struct{}        // stored, maybe not yet below the ack floor

	events, batches, inserts, retries, skipped, badBatches, badEvents atomic.Uint64
	insertNanos, readNanos                                            atomic.Uint64

	ack func(jetstream.Msg) error // tests lose some
}

// NewIngester creates the stream, the consumer and the table if needed, and
// learns which batches the stream still holds are already in ClickHouse.
func NewIngester(ctx context.Context, js jetstream.JetStream, ch *ClickHouse, o IngesterOptions, so StreamOptions) (*Ingester, error) {
	if o.FlushRows == 0 {
		o.FlushRows = 500_000
	}
	if o.FlushEvery == 0 {
		o.FlushEvery = time.Second
	}
	if o.AckWait == 0 {
		o.AckWait = 2 * time.Minute
	}
	if o.Inserters == 0 {
		o.Inserters = 2
	}
	if err := EnsureStream(ctx, js, so); err != nil {
		return nil, err
	}
	stream, err := js.Stream(ctx, Stream)
	if err != nil {
		return nil, err
	}
	cons, err := js.CreateOrUpdateConsumer(ctx, Stream, jetstream.ConsumerConfig{
		Durable:       Consumer,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       o.AckWait,
		MaxAckPending: 100_000,
	})
	if err != nil {
		return nil, err
	}
	if err := ch.Migrate(ctx); err != nil {
		return nil, err
	}
	in := &Ingester{
		cons: cons, ch: ch, o: o, streamID: uint64(stream.CachedInfo().Created.UnixNano()),
		inflight: map[uint64][]jetstream.Msg{}, stored: map[uint64]struct{}{},
		ack: func(m jetstream.Msg) error { return m.Ack() },
	}
	floor, err := in.ackFloor(ctx)
	if err != nil {
		return nil, err
	}
	held, err := ch.Query(ctx, fmt.Sprintf("SELECT DISTINCT stream_seq FROM %s WHERE stream_id = %d AND stream_seq > %d", Table, in.streamID, floor))
	if err != nil {
		return nil, err
	}
	for _, f := range strings.Fields(held) {
		seq, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("audit: reading stored batches: %q", f)
		}
		in.stored[seq] = struct{}{}
	}
	return in, nil
}

func (in *Ingester) ackFloor(ctx context.Context) (uint64, error) {
	info, err := in.cons.Info(ctx)
	if err != nil {
		return 0, err
	}
	return info.AckFloor.Stream, nil
}

// Backlog is how many batches wait on the stream, delivered or not, until
// ClickHouse has them.
func (in *Ingester) Backlog(ctx context.Context) (uint64, error) {
	info, err := in.cons.Info(ctx)
	if err != nil {
		return 0, err
	}
	return info.NumPending + uint64(info.NumAckPending), nil
}

// Stats returns the counts so far.
func (in *Ingester) Stats() IngestStats {
	return IngestStats{
		Events: in.events.Load(), Batches: in.batches.Load(), Inserts: in.inserts.Load(),
		Retries: in.retries.Load(), Skipped: in.skipped.Load(), BadBatches: in.badBatches.Load(),
		BadEvents: in.badEvents.Load(), InsertNanos: in.insertNanos.Load(), ReadNanos: in.readNanos.Load(),
	}
}

// chunk is one insert's worth of batches.
type chunk struct {
	rows    []byte
	events  uint64
	seqs    []uint64 // stream sequences of its batches
	msgs    []jetstream.Msg
	traces  []received
	started time.Time
}

// token names a chunk for ClickHouse's insert deduplication, so retrying
// the same insert stores it once.
func (c *chunk) token() string {
	h := fnv.New64a()
	for _, s := range c.seqs {
		binary.Write(h, binary.LittleEndian, s)
	}
	return fmt.Sprintf("katana-audit-%d-%d-%x", c.seqs[0], len(c.seqs), h.Sum64())
}

// Run ingests until ctx ends. One goroutine reads and encodes batches into
// chunks while Inserters others insert chunks and then acknowledge their
// batches: the stream forgets a batch only once ClickHouse has it.
func (in *Ingester) Run(ctx context.Context) error {
	it, err := in.cons.Messages(jetstream.PullMaxMessages(512))
	if err != nil {
		return err
	}
	defer it.Stop()
	chunks := make(chan *chunk, in.o.Inserters)
	readErr := make(chan error, 1)
	go func() { readErr <- in.read(ctx, it, chunks); close(chunks) }()
	var wg sync.WaitGroup
	for range in.o.Inserters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range chunks {
				in.store(ctx, c)
			}
		}()
	}
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				in.prune(ctx)
			}
		}
	}()
	wg.Wait()
	return <-readErr
}

func (in *Ingester) read(ctx context.Context, it jetstream.MessagesContext, out chan<- *chunk) error {
	var c *chunk
	for ctx.Err() == nil {
		wait := 250 * time.Millisecond
		if c != nil {
			wait = min(wait, max(time.Millisecond, in.o.FlushEvery-time.Since(c.started)))
		}
		msg, err := it.Next(jetstream.NextMaxWait(wait))
		switch {
		case err == nil:
			c = in.take(c, msg)
		case errors.Is(err, nats.ErrTimeout):
		case errors.Is(err, jetstream.ErrMsgIteratorClosed):
			return err
		default:
			if ctx.Err() == nil {
				slog.Warn("audit: reading the stream", "err", err)
			}
		}
		if c != nil && (c.events >= uint64(in.o.FlushRows) || time.Since(c.started) >= in.o.FlushEvery) {
			select {
			case out <- c:
				c = nil
			case <-ctx.Done():
			}
		}
	}
	return ctx.Err()
}

// take adds one delivered batch to the chunk, unless it is stored already
// or on its way.
func (in *Ingester) take(c *chunk, msg jetstream.Msg) *chunk {
	t0 := time.Now()
	meta, err := msg.Metadata()
	if err != nil {
		return c
	}
	seq := meta.Sequence.Stream
	in.mu.Lock()
	if _, done := in.stored[seq]; done {
		in.mu.Unlock()
		in.skipped.Add(1)
		in.ack(msg)
		return c
	}
	if copies, onItsWay := in.inflight[seq]; onItsWay {
		in.inflight[seq] = append(copies, msg)
		in.mu.Unlock()
		return c
	}
	in.inflight[seq] = nil
	in.mu.Unlock()

	if c == nil {
		c = &chunk{rows: make([]byte, 0, 64<<20), started: time.Now()}
	}
	c.seqs = append(c.seqs, seq)
	c.msgs = append(c.msgs, msg)
	n, err := in.encode(c, msg.Data(), seq)
	if err != nil {
		in.badBatches.Add(1)
		slog.Error("audit: dropped an unreadable batch", "stream_seq", seq, "subject", msg.Subject(), "err", err)
	}
	c.events += uint64(n)
	c.traces = append(c.traces, receivedTraces(msg, seq)...)
	in.readNanos.Add(uint64(time.Since(t0)))
	return c
}

// encode appends a batch's events to the chunk as RowBinary rows.
func (in *Ingester) encode(c *chunk, data []byte, streamSeq uint64) (int, error) {
	bt, err := ReadBatch(data)
	if err != nil {
		return 0, err
	}
	start, n := len(c.rows), 0
	var e RawEvent
	for {
		ok, err := bt.Next(&e)
		if err != nil {
			c.rows = c.rows[:start] // all of a batch or none of it
			return 0, err
		}
		if !ok {
			return n, nil
		}
		if _, known := Kinds[e.Kind]; !known {
			in.badEvents.Add(1)
			continue
		}
		b := binary.LittleEndian.AppendUint64(c.rows, uint64(e.Micros))
		b = append(b, byte(e.Kind))
		for _, f := range e.Fields {
			b = binary.AppendUvarint(b, uint64(len(f)))
			b = append(b, f...)
		}
		b = binary.AppendUvarint(b, uint64(len(bt.Node)))
		b = append(b, bt.Node...)
		b = binary.LittleEndian.AppendUint64(b, e.Seq)
		b = binary.LittleEndian.AppendUint64(b, in.streamID)
		c.rows = binary.LittleEndian.AppendUint64(b, streamSeq)
		n++
	}
}

// store inserts a chunk until ClickHouse takes it, then acknowledges every
// delivery of its batches.
func (in *Ingester) store(ctx context.Context, c *chunk) {
	wait := 100 * time.Millisecond
	for c.events > 0 {
		ictx, cancel := context.WithTimeout(context.Background(), time.Minute)
		t0 := time.Now()
		err := in.ch.insert(ictx, insertRows, c.token(), c.rows)
		cancel()
		if err == nil {
			in.inserts.Add(1)
			in.insertNanos.Add(uint64(time.Since(t0)))
			traceStored(c, t0, time.Now())
			break
		}
		in.retries.Add(1)
		slog.Warn("audit: insert failed, retrying", "events", c.events, "err", err)
		select {
		case <-ctx.Done():
			// Not acknowledged: the stream delivers these batches again.
			in.mu.Lock()
			for _, s := range c.seqs {
				delete(in.inflight, s)
			}
			in.mu.Unlock()
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 10*time.Second)
	}
	acks := in.finish(c)
	failed := 0
	for _, m := range acks {
		if in.ack(m) != nil {
			failed++
		}
	}
	if failed > 0 {
		// The stream delivers those again, and they are acknowledged then.
		slog.Warn("audit: acknowledgements failed", "failed", failed, "of", len(acks))
	}
}

// finish records a chunk as stored and returns every delivery of its
// batches, to acknowledge.
func (in *Ingester) finish(c *chunk) []jetstream.Msg {
	in.events.Add(c.events)
	in.batches.Add(uint64(len(c.seqs)))
	acks := c.msgs
	in.mu.Lock()
	defer in.mu.Unlock()
	for _, s := range c.seqs {
		acks = append(acks, in.inflight[s]...)
		delete(in.inflight, s)
		in.stored[s] = struct{}{}
	}
	return acks
}

// prune forgets stored batches the stream will never deliver again: those
// at or below the consumer's acknowledgement floor.
func (in *Ingester) prune(ctx context.Context) {
	floor, err := in.ackFloor(ctx)
	if err != nil {
		return
	}
	in.mu.Lock()
	for s := range in.stored {
		if s <= floor {
			delete(in.stored, s)
		}
	}
	in.mu.Unlock()
}
