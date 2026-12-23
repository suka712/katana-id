package audit

import (
	"slices"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// fakeMsg is a delivery of the batch at stream sequence seq.
type fakeMsg struct {
	jetstream.Msg
	seq  uint64
	data []byte
}

func (m fakeMsg) Metadata() (*jetstream.MsgMetadata, error) {
	return &jetstream.MsgMetadata{Sequence: jetstream.SequencePair{Stream: m.seq}}, nil
}
func (m fakeMsg) Data() []byte         { return m.data }
func (m fakeMsg) Subject() string      { return "katana.audit.test" }
func (m fakeMsg) Headers() nats.Header { return nil }

// TestDeliveriesInAnyOrder: the stream may deliver batches out of order and
// more than once. Only a batch that was stored may be acknowledged without
// being stored, whatever came before it.
func TestDeliveriesInAnyOrder(t *testing.T) {
	var acked []uint64
	in := &Ingester{inflight: map[uint64][]jetstream.Msg{}, stored: map[uint64]struct{}{}}
	in.ack = func(m jetstream.Msg) error { acked = append(acked, m.(fakeMsg).seq); return nil }
	deliver := func(c *chunk, seq uint64) *chunk { return in.take(c, fakeMsg{seq: seq, data: mustBatch(t)}) }

	c := deliver(nil, 5)
	c = deliver(c, 3) // late: 3 was never seen, so it is new
	c = deliver(c, 5) // again while on its way: held, not stored twice
	if !slices.Equal(c.seqs, []uint64{5, 3}) || c.events != 2 || len(acked) != 0 {
		t.Fatalf("chunk %v with %d events, acked %v", c.seqs, c.events, acked)
	}
	for _, m := range in.finish(c) {
		in.ack(m)
	}
	slices.Sort(acked)
	if !slices.Equal(acked, []uint64{3, 5, 5}) {
		t.Fatalf("after storing, acknowledged %v, want both deliveries of 5 and the one of 3", acked)
	}

	acked = nil
	c = deliver(nil, 3) // stored: acknowledged again, not stored again
	c = deliver(c, 4)   // below a stored batch, but never seen: new
	if !slices.Equal(acked, []uint64{3}) || c == nil || !slices.Equal(c.seqs, []uint64{4}) {
		t.Fatalf("acked %v, chunk %+v", acked, c)
	}
}
