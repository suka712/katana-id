package audit

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/internal/natsembed"
)

func TestBatchRoundTrip(t *testing.T) {
	node := "verifier-1"
	base := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC).UnixMicro()
	events := []Event{
		{Kind: KindVerify, Outcome: "ok", User: "u_1", Agent: "scheduler-7", Audience: "calendar", Task: "t", TokenID: "j1"},
		{Kind: KindDecide, Outcome: "denied", User: "u_2", Action: "events.delete", Rule: "line 8"},
		{Kind: KindRevoke, Outcome: "ok", User: strings.Repeat("x", MaxField+10)},
	}
	b := make([]byte, headerLen(node))
	for i := range events {
		b = appendEvent(b, uint64(i+10), base+int64(i)*7-3, base, &events[i])
	}
	putHeader(b, node, uint32(len(events)), base)

	bt, err := ReadBatch(b)
	if err != nil || bt.Node != node || bt.Count != 3 {
		t.Fatalf("header: %+v %v", bt, err)
	}
	var e RawEvent
	for i := range events {
		ok, err := bt.Next(&e)
		if !ok || err != nil {
			t.Fatalf("event %d: %v %v", i, ok, err)
		}
		want := events[i]
		want.Time = time.UnixMicro(base + int64(i)*7 - 3)
		want.User = want.User[:min(len(want.User), MaxField)]
		if got := e.Event(); got != want || e.Seq != uint64(i+10) {
			t.Fatalf("event %d: got %+v seq %d, want %+v", i, got, e.Seq, want)
		}
	}
	if ok, err := bt.Next(&e); ok || err != nil {
		t.Fatalf("after the last: %v %v", ok, err)
	}
	for cut := 0; cut < len(b); cut += 7 {
		bt, err := ReadBatch(b[:cut])
		for err == nil {
			var ok bool
			if ok, err = bt.Next(&e); !ok && err == nil {
				t.Fatalf("a batch cut at %d of %d bytes read as whole", cut, len(b))
			}
		}
	}
}

func startBus(t *testing.T) jetstream.JetStream {
	t.Helper()
	ns, err := natsembed.Start(natsembed.Options{MaxStore: 256 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ns.Close)
	nc, err := ns.Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	return js
}

// readAll takes every batch off the stream and returns the events by seq.
func readAll(t *testing.T, js jetstream.JetStream) map[uint64]Event {
	t.Helper()
	ctx := context.Background()
	cons, err := js.CreateOrUpdateConsumer(ctx, Stream, jetstream.ConsumerConfig{Durable: "test", AckPolicy: jetstream.AckExplicitPolicy})
	if err != nil {
		t.Fatal(err)
	}
	got := map[uint64]Event{}
	for {
		batch, err := cons.Fetch(100, jetstream.FetchMaxWait(300*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for msg := range batch.Messages() {
			n++
			bt, err := ReadBatch(msg.Data())
			if err != nil {
				t.Fatal(err)
			}
			var e RawEvent
			for {
				ok, err := bt.Next(&e)
				if err != nil {
					t.Fatal(err)
				}
				if !ok {
					break
				}
				if _, dup := got[e.Seq]; dup {
					t.Fatalf("seq %d twice", e.Seq)
				}
				got[e.Seq] = e.Event()
			}
			msg.Ack()
		}
		if n == 0 {
			return got
		}
	}
}

func TestEmitterPublishesEveryEvent(t *testing.T) {
	js := startBus(t)
	ctx := context.Background()
	em, err := NewEmitter(ctx, js, EmitterOptions{Node: "test", BatchBytes: 4 << 10}, StreamOptions{MaxBytes: 64 << 20})
	if err != nil {
		t.Fatal(err)
	}
	const workers, each = 8, 5000
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				em.Emit(Event{Kind: KindVerify, Outcome: "ok", User: fmt.Sprintf("u%d", w), Task: strconv.Itoa(i)})
			}
		}()
	}
	wg.Wait()
	st := em.Close(ctx)
	if st.Emitted != workers*each || st.Published != st.Emitted || st.Dropped != 0 {
		t.Fatalf("stats %+v", st)
	}
	got := readAll(t, js)
	if len(got) != workers*each {
		t.Fatalf("%d events on the stream, want %d", len(got), workers*each)
	}
	for seq, e := range got {
		if seq == 0 || e.Kind != KindVerify || e.Outcome != "ok" {
			t.Fatalf("seq %d: %+v", seq, e)
		}
	}
}

func TestEmitterFlushesQuietTraffic(t *testing.T) {
	js := startBus(t)
	ctx := context.Background()
	em, err := NewEmitter(ctx, js, EmitterOptions{Node: "quiet", FlushEvery: 20 * time.Millisecond}, StreamOptions{MaxBytes: 64 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer em.Close(ctx)
	em.Emit(Event{Kind: KindIssue, Outcome: "ok"})
	for i := 0; em.Stats().Published != 1; i++ {
		if i == 100 {
			t.Fatalf("one event never went out: %+v", em.Stats())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := em.Node(); !strings.HasPrefix(n, "quiet-") || len(n) < 10 {
		t.Fatalf("node %q", n)
	}
}

func TestEmitterRefusesBadNodes(t *testing.T) {
	js := startBus(t)
	for _, n := range []string{"", "a.b", "a b", "a>"} {
		if _, err := NewEmitter(context.Background(), js, EmitterOptions{Node: n}, StreamOptions{MaxBytes: 64 << 20}); err == nil {
			t.Errorf("node %q accepted", n)
		}
	}
}

// TestIngest runs emitter, stream and ingester into a real ClickHouse:
// TEST_CLICKHOUSE_URL=http://user:pass@127.0.0.1:8123/db (the database is
// emptied first).
func TestIngest(t *testing.T) {
	dsn := os.Getenv("TEST_CLICKHOUSE_URL")
	if dsn == "" {
		t.Skip("TEST_CLICKHOUSE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ch, err := OpenClickHouse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Exec(ctx, "DROP TABLE IF EXISTS "+Table+" SYNC"); err != nil {
		t.Fatal(err)
	}
	js := startBus(t)
	so := StreamOptions{MaxBytes: 64 << 20}

	// Events published before the ingester starts wait on the stream.
	em, err := NewEmitter(ctx, js, EmitterOptions{Node: "ingest-test", BatchBytes: 8 << 10}, so)
	if err != nil {
		t.Fatal(err)
	}
	const n = 30_000
	when := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	for i := range n {
		em.Emit(Event{Time: when.Add(time.Duration(i) * time.Microsecond), Kind: Kind(1 + i%4), Outcome: "ok", User: "u" + strconv.Itoa(i%10), Agent: "a", Rule: "line 1", TokenID: "j" + strconv.Itoa(i)})
	}
	if st := em.Close(ctx); st.Published != n {
		t.Fatalf("emitter %+v", st)
	}

	run := func(want uint64) *Ingester {
		t.Helper()
		return runIngester(ctx, t, js, ch, so, want)
	}
	run(n)
	count := func() string {
		got, err := ch.Query(ctx, "SELECT count(), uniqExact(node, seq), countIf(kind = 'revoke'), min(time) FROM "+Table)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := fmt.Sprintf("%d\t%d\t%d\t2026-12-19 10:00:00.000000", n, n, n/4)
	if got := count(); got != want {
		t.Fatalf("stored %q, want %q", got, want)
	}

	// A restarted ingester resumes after what ClickHouse has, and stores
	// only what came since.
	em2, err := NewEmitter(ctx, js, EmitterOptions{Node: "ingest-test"}, so)
	if err != nil {
		t.Fatal(err)
	}
	em2.Emit(Event{Kind: KindIssue, Outcome: "ok"})
	em2.Close(ctx)
	in := run(1)
	if st := in.Stats(); st.Events != 1 || st.BadBatches != 0 {
		t.Fatalf("second run %+v", st)
	}
	if got, _ := ch.Query(ctx, "SELECT count(), uniqExact(node, seq), uniqExact(node) FROM "+Table); got != fmt.Sprintf("%d\t%d\t2", n+1, n+1) {
		t.Fatalf("after the restart: %q", got)
	}

	// A stream made anew numbers its batches from 1 again: its rows are new
	// even though the table has higher numbers from the old stream.
	js2 := startBus(t)
	em3, err := NewEmitter(ctx, js2, EmitterOptions{Node: "new-stream"}, so)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		em3.Emit(Event{Kind: KindVerify, Outcome: "ok"})
	}
	em3.Close(ctx)
	if st := runIngester(ctx, t, js2, ch, so, 5).Stats(); st.Events != 5 || st.Skipped != 0 {
		t.Fatalf("new stream: %+v", st)
	}

	// Acknowledgements get lost: the stream delivers stored batches again,
	// and an ingester restarted after inserting but before acknowledging
	// finds them stored. Every event is still stored once.
	js3 := startBus(t)
	em4, err := NewEmitter(ctx, js3, EmitterOptions{Node: "lost-acks", BatchBytes: 2 << 10}, so)
	if err != nil {
		t.Fatal(err)
	}
	const m = 5000
	for i := range m {
		em4.Emit(Event{Kind: KindVerify, Outcome: "ok", TokenID: strconv.Itoa(i)})
	}
	em4.Close(ctx)
	lossy := func(in *Ingester, every int) {
		var mu sync.Mutex
		seen := map[string]int{}
		in.ack = func(msg jetstream.Msg) error {
			meta, _ := msg.Metadata()
			mu.Lock()
			defer mu.Unlock()
			k := strconv.FormatUint(meta.Sequence.Stream, 10)
			seen[k]++
			if every > 0 && seen[k] == 1 && meta.Sequence.Stream%uint64(every) == 0 {
				return nil // lost on the way
			}
			if every < 0 {
				return nil // lost, all of them
			}
			return msg.Ack()
		}
	}
	countRun := func() string {
		got, _ := ch.Query(ctx, "SELECT count(), uniqExact(node, seq) FROM "+Table+" WHERE node LIKE 'lost-acks-%'")
		return got
	}
	opts := IngesterOptions{FlushRows: 600, FlushEvery: 50 * time.Millisecond, AckWait: time.Second}
	// First: store everything, acknowledge nothing, stop (a crash).
	in1, err := NewIngester(ctx, js3, ch, opts, so)
	if err != nil {
		t.Fatal(err)
	}
	lossy(in1, -1)
	runUntil(ctx, t, in1, func() bool { return in1.Stats().Events == m })
	// Then: a new ingester finds them stored, and loses every third
	// acknowledgement, which the stream answers by delivering again.
	in2, err := NewIngester(ctx, js3, ch, opts, so)
	if err != nil {
		t.Fatal(err)
	}
	lossy(in2, 3)
	stream, _ := js3.Stream(ctx, Stream)
	runUntil(ctx, t, in2, func() bool {
		info, err := stream.Info(ctx)
		return err == nil && info.State.Msgs == 0
	})
	if st := in2.Stats(); st.Events != 0 || st.Skipped < in1.Stats().Batches {
		t.Fatalf("after the crash: %+v (first run stored %d batches)", st, in1.Stats().Batches)
	}
	if got := countRun(); got != fmt.Sprintf("%d\t%d", m, m) {
		t.Fatalf("lost acknowledgements: stored %q, want %d once each", got, m)
	}

	// The same insert twice is stored once.
	c := &chunk{events: 1}
	in.encode(c, mustBatch(t), 1<<40)
	for range 2 {
		if err := ch.insert(ctx, insertRows, "dup-test", c.rows); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := ch.Query(ctx, "SELECT count() FROM "+Table+" WHERE stream_seq = 1099511627776"); got != "1" {
		t.Fatalf("a repeated insert stored %s times", got)
	}
}

// mustBatch is one event, dated now: the table's TTL drops old rows on insert.
func mustBatch(t *testing.T) []byte {
	now := time.Now().UnixMicro()
	b := make([]byte, headerLen("x"))
	b = appendEvent(b, 1, now, now, &Event{Kind: KindVerify, Outcome: "ok"})
	putHeader(b, "x", 1, now)
	return b
}

// runIngester ingests until want events are stored, then stops.
func runIngester(ctx context.Context, t *testing.T, js jetstream.JetStream, ch *ClickHouse, so StreamOptions, want uint64) *Ingester {
	t.Helper()
	in, err := NewIngester(ctx, js, ch, IngesterOptions{FlushRows: 7000, FlushEvery: 100 * time.Millisecond}, so)
	if err != nil {
		t.Fatal(err)
	}
	rctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { in.Run(rctx); close(done) }()
	for i := 0; in.Stats().Events < want; i++ {
		if i == 300 {
			t.Fatalf("ingested %+v, want %d events", in.Stats(), want)
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	<-done
	return in
}

// runUntil runs the ingester until done says so, then stops it.
func runUntil(ctx context.Context, t *testing.T, in *Ingester, done func() bool) {
	t.Helper()
	rctx, stop := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() { in.Run(rctx); close(finished) }()
	for i := 0; !done(); i++ {
		if i == 500 {
			stop()
			t.Fatalf("not done after 10s: %+v", in.Stats())
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	<-finished
}
