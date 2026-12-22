package audit

import (
	"context"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// Tracing. An event of a sampled request carries the request's trace context
// (Event.Trace) to its batch, and the batch carries it to the ingester in a
// message header, beside the events rather than in them: the wire format and
// the table don't change, and an event that isn't sampled costs nothing. One
// trace then shows a request from the HTTP call to its row in ClickHouse.

const (
	tracerName = "gitlab.com/nauri/katana-id/server/audit"
	// traceHeader has one W3C traceparent per sampled event in the batch.
	traceHeader = "Katana-Trace"
	// maxTraces caps a batch's header: with everything sampled, a full batch
	// would otherwise have hundreds. The rest of the traces end at the emitter.
	maxTraces = 32
)

var w3c propagation.TraceContext

// TraceParent is the W3C traceparent of ctx's span if it is sampled, for
// Event.Trace, and otherwise empty.
func TraceParent(ctx context.Context) string {
	if !trace.SpanContextFromContext(ctx).IsSampled() {
		return ""
	}
	return traceParent(ctx)
}

func traceParent(ctx context.Context) string {
	c := propagation.MapCarrier{}
	w3c.Inject(ctx, c)
	return c["traceparent"]
}

func withParent(ctx context.Context, traceparent string) context.Context {
	return w3c.Extract(ctx, propagation.MapCarrier{"traceparent": traceparent})
}

// traced is a sampled event waiting in a buffer.
type traced struct {
	parent string
	at     time.Time
}

// startPublish opens a span per sampled event, from when it was emitted, and
// returns what the batch's header carries on.
func startPublish(events []traced, batch string, count uint32) (spans []trace.Span, parents []string) {
	if len(events) == 0 {
		return nil, nil
	}
	tracer := otel.Tracer(tracerName)
	for _, e := range events {
		ctx, span := tracer.Start(withParent(context.Background(), e.parent), "audit publish",
			trace.WithSpanKind(trace.SpanKindProducer), trace.WithTimestamp(e.at),
			trace.WithAttributes(
				attribute.String("messaging.system", "nats"),
				attribute.String("messaging.destination.name", Stream),
				attribute.String("messaging.message.id", batch),
				attribute.Int("messaging.batch.message_count", int(count))))
		spans = append(spans, span)
		parents = append(parents, traceParent(ctx))
	}
	return spans, parents
}

func endPublish(spans []trace.Span, err error) {
	for _, s := range spans {
		if err != nil {
			s.SetStatus(codes.Error, "dropped: "+err.Error())
		}
		s.End()
	}
}

// received is a sampled event on its way to ClickHouse.
type received struct {
	parent string
	at     time.Time
	seq    uint64
}

func receivedTraces(msg jetstream.Msg, seq uint64) []received {
	parents := msg.Headers()[traceHeader]
	if len(parents) == 0 {
		return nil
	}
	now := time.Now()
	out := make([]received, 0, min(len(parents), maxTraces))
	for _, p := range parents[:min(len(parents), maxTraces)] {
		out = append(out, received{parent: p, at: now, seq: seq})
	}
	return out
}

// traceStored records, for each sampled event of a stored chunk, how long it
// waited for its insert and how long the insert took.
func traceStored(c *chunk, insertStart, insertEnd time.Time) {
	if len(c.traces) == 0 {
		return
	}
	tracer := otel.Tracer(tracerName)
	for _, r := range c.traces {
		ctx, store := tracer.Start(withParent(context.Background(), r.parent), "audit store",
			trace.WithSpanKind(trace.SpanKindConsumer), trace.WithTimestamp(r.at),
			trace.WithAttributes(
				attribute.String("messaging.system", "nats"),
				attribute.String("messaging.destination.name", Stream),
				attribute.Int64("messaging.nats.stream.sequence", int64(r.seq))))
		_, insert := tracer.Start(ctx, "INSERT "+Table,
			trace.WithSpanKind(trace.SpanKindClient), trace.WithTimestamp(insertStart),
			trace.WithAttributes(
				attribute.String("db.system.name", "clickhouse"),
				attribute.String("db.collection.name", Table),
				attribute.Int("db.operation.batch.size", int(c.events))))
		insert.End(trace.WithTimestamp(insertEnd))
		store.End(trace.WithTimestamp(insertEnd))
	}
}
