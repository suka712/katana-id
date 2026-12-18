package audit

import (
	"context"
	"errors"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

const (
	Stream = "KATANA_AUDIT"
	// Subjects: each emitter publishes on katana.audit.<node>.
	Subjects = "katana.audit.>"
	// Consumer is the ingester's durable consumer.
	Consumer = "clickhouse"
	// Dedupe is how long the stream remembers a batch id, so a batch
	// published twice (a retry after a lost reply) is stored once.
	Dedupe = 2 * time.Minute
)

// StreamOptions shape the stream when an emitter or ingester creates it.
type StreamOptions struct {
	// MaxBytes is the backlog the stream holds before refusing new batches.
	// Default 1 GiB: at 100 bytes an event, ten million events.
	MaxBytes int64
	Replicas int
}

// EnsureStream creates the stream if it doesn't exist, and otherwise leaves
// it as it is: emitters and ingesters may start with different options, and
// the first one decides (change it afterwards with the nats CLI). It is a
// work queue on disk: a batch stays until the ingester has stored it, and
// when the backlog is full the stream refuses new batches rather than drop
// stored ones.
func EnsureStream(ctx context.Context, js jetstream.JetStream, o StreamOptions) error {
	if o.MaxBytes == 0 {
		o.MaxBytes = 1 << 30
	}
	if _, err := js.Stream(ctx, Stream); err == nil {
		return nil
	} else if !errors.Is(err, jetstream.ErrStreamNotFound) {
		return err
	}
	_, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name:       Stream,
		Subjects:   []string{Subjects},
		Retention:  jetstream.WorkQueuePolicy,
		Storage:    jetstream.FileStorage,
		Replicas:   max(1, o.Replicas),
		MaxBytes:   o.MaxBytes,
		Discard:    jetstream.DiscardNew,
		Duplicates: Dedupe,
		MaxMsgSize: 1 << 20,
	})
	return err
}
