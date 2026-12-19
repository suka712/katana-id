package activity

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/internal/natsembed"
)

// TestFollowShowsARepeatOnce: an emitter that publishes a batch again,
// after an ack it never got, doesn't make its events show twice.
func TestFollowShowsARepeatOnce(t *testing.T) {
	ns, err := natsembed.Start(natsembed.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ns.Close()
	nc, err := ns.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	h := NewHub()
	sub, err := Follow(nc, h)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Unsubscribe()
	raw, err := nc.SubscribeSync(audit.Subjects) // to capture the batch as sent
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	js, _ := jetstream.New(nc)
	em, err := audit.NewEmitter(ctx, js, audit.EmitterOptions{Node: "v1"}, audit.StreamOptions{MaxBytes: 16 << 20})
	if err != nil {
		t.Fatal(err)
	}
	em.Emit(audit.Event{Kind: audit.KindDecide, Outcome: "ok", User: "u1", Agent: "a", Action: "events.create"})
	em.Emit(audit.Event{Kind: audit.KindVerify, Outcome: "expired"}) // no user: not shown
	em.Close(ctx)

	sent, err := raw.NextMsg(5 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if sent.Header.Get(nats.MsgIdHdr) == "" {
		t.Fatal("the emitter's batches carry no id")
	}
	again := nats.NewMsg(sent.Subject)
	again.Header, again.Data = sent.Header, sent.Data
	if err := nc.PublishMsg(again); err != nil {
		t.Fatal(err)
	}
	nc.Flush()
	if _, err := raw.NextMsg(5 * time.Second); err != nil { // Follow has had it too
		t.Fatal(err)
	}
	nc.Flush()
	time.Sleep(50 * time.Millisecond)
	if got := h.Recent("u1"); len(got) != 1 || got[0].Action != "events.create" {
		t.Fatalf("u1: %+v", got)
	}
	if h.Size() != 1 {
		t.Fatalf("%d users", h.Size())
	}
}
