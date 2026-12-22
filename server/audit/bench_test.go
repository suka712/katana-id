package audit

import (
	"context"
	"testing"
)

// BenchmarkEmit is what a verifier pays per event, every core emitting. The
// stream is left out (batches go nowhere), so this is Emit alone.
func BenchmarkEmit(b *testing.B) {
	em := newEmitter(EmitterOptions{Node: "bench", BatchBytes: 64 << 10, FlushEvery: 100e6, QueueBatches: 1024, Publishers: 4},
		func(context.Context, string, []byte, string, []string) error { return nil })
	defer em.Close(context.Background())
	e := Event{Kind: KindDecide, Outcome: "ok", User: "3f2a9c1e-5b7d-4e8f-9a0b-1c2d3e4f5a6b", Agent: "scheduler-7", Audience: "calendar", Action: "events.create", Rule: "line 2", Task: "task-8f3a", TokenID: "Zk3xQ9mP2vL8nR4tW6yB1c"}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			em.Emit(e)
		}
	})
	b.StopTimer()
	if st := em.Close(context.Background()); st.Dropped > 0 {
		b.Logf("%d of %d dropped: the no-op publishers fell behind", st.Dropped, st.Emitted)
	}
}
