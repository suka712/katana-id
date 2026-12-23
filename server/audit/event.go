// Package audit records what Katana decides: every token issued, checked,
// allowed or denied, and every revocation, as one event.
//
// Recording never slows the decision. An Emitter encodes events into
// per-shard buffers and publishes them in batches to a JetStream stream on
// disk (Stream), which keeps each batch until it is stored. An Ingester
// moves batches from the stream into ClickHouse and acknowledges them only
// once ClickHouse has them, so an outage of either end delays events but
// loses none. If the stream stays full long enough for an emitter's queue to
// fill too, the emitter drops whole batches and counts them (Stats.Dropped):
// a missing event is always a counted one.
package audit

import (
	"encoding/binary"
	"errors"
	"time"
)

// Kind is what happened.
type Kind uint8

const (
	KindIssue  Kind = 1 // a token was issued, or refused
	KindVerify Kind = 2 // a token was checked
	KindDecide Kind = 3 // a policy allowed or denied an action
	KindRevoke Kind = 4 // tokens were revoked
)

// Kinds names each kind as the ClickHouse enum does.
var Kinds = map[Kind]string{KindIssue: "issue", KindVerify: "verify", KindDecide: "decide", KindRevoke: "revoke"}

// Event is one thing Katana did. Strings over MaxField bytes are cut.
type Event struct {
	Time     time.Time // zero means now
	Kind     Kind
	Outcome  string // "ok", or why not: "denied", "expired", "revoked", ...
	User     string
	Agent    string
	Audience string
	Action   string
	Rule     string // the policy rule that decided, if any
	Task     string
	TokenID  string // the token's jti
	// Trace is the W3C traceparent of a sampled request (TraceParent), or
	// empty. It links the request's trace to the event's way into the audit
	// log, and isn't stored with it.
	Trace string
}

// MaxField caps each string field of an event, in bytes.
const MaxField = 512

// A batch on the wire, all integers little-endian:
//
//	"KA" 1                       magic and version
//	uvarint len, node            the emitter that wrote it
//	uint32 count                 events that follow
//	int64 base                   unix microseconds the times are relative to
//	count × event:
//	  uvarint seq                unique per node: node+seq names the event
//	  varint  time - base        microseconds
//	  byte    kind
//	  8 × (uvarint len, bytes)   outcome user agent audience action rule task token
const version = 1

// fields lists an event's strings in wire order.
func (e *Event) fields() [8]string {
	return [8]string{e.Outcome, e.User, e.Agent, e.Audience, e.Action, e.Rule, e.Task, e.TokenID}
}

func headerLen(node string) int {
	return 3 + uvarintLen(uint64(len(node))) + len(node) + 4 + 8
}

func putHeader(b []byte, node string, count uint32, base int64) {
	b[0], b[1], b[2] = 'K', 'A', version
	n := 3 + binary.PutUvarint(b[3:], uint64(len(node)))
	n += copy(b[n:], node)
	binary.LittleEndian.PutUint32(b[n:], count)
	binary.LittleEndian.PutUint64(b[n+4:], uint64(base))
}

func appendEvent(b []byte, seq uint64, micros, base int64, e *Event) []byte {
	b = binary.AppendUvarint(b, seq)
	b = binary.AppendVarint(b, micros-base)
	b = append(b, byte(e.Kind))
	for _, s := range e.fields() {
		if len(s) > MaxField {
			s = s[:MaxField]
		}
		b = binary.AppendUvarint(b, uint64(len(s)))
		b = append(b, s...)
	}
	return b
}

func uvarintLen(x uint64) int {
	n := 1
	for x >= 0x80 {
		x >>= 7
		n++
	}
	return n
}

// ErrBadBatch is returned for a batch that isn't one, or is cut short.
var ErrBadBatch = errors.New("audit: malformed batch")

// Batch is a decoded batch header; Next reads its events in order.
type Batch struct {
	Node  string
	Count int
	base  int64
	rest  []byte
	read  int
}

// ReadBatch reads a batch's header.
func ReadBatch(b []byte) (*Batch, error) {
	if len(b) < 3 || b[0] != 'K' || b[1] != 'A' || b[2] != version {
		return nil, ErrBadBatch
	}
	b = b[3:]
	l, n := binary.Uvarint(b)
	if n <= 0 || uint64(len(b)-n) < l+12 {
		return nil, ErrBadBatch
	}
	node := string(b[n : n+int(l)])
	b = b[n+int(l):]
	return &Batch{
		Node:  node,
		Count: int(binary.LittleEndian.Uint32(b)),
		base:  int64(binary.LittleEndian.Uint64(b[4:])),
		rest:  b[12:],
	}, nil
}

// RawEvent is an event as stored in a batch: its strings point into the
// batch, so it is only valid until the batch's bytes are reused.
type RawEvent struct {
	Seq    uint64
	Micros int64
	Kind   Kind
	Fields [8][]byte // outcome user agent audience action rule task token
}

// Next reads the next event into e. It returns false after the last one,
// and ErrBadBatch if the batch ends early or has bytes to spare.
func (bt *Batch) Next(e *RawEvent) (bool, error) {
	if bt.read == bt.Count {
		if len(bt.rest) != 0 {
			return false, ErrBadBatch
		}
		return false, nil
	}
	b := bt.rest
	seq, n := binary.Uvarint(b)
	if n <= 0 {
		return false, ErrBadBatch
	}
	b = b[n:]
	d, n := binary.Varint(b)
	if n <= 0 || len(b) < n+1 {
		return false, ErrBadBatch
	}
	e.Seq, e.Micros, e.Kind = seq, bt.base+d, Kind(b[n])
	b = b[n+1:]
	for i := range e.Fields {
		l, n := binary.Uvarint(b)
		if n <= 0 || uint64(len(b)-n) < l {
			return false, ErrBadBatch
		}
		e.Fields[i] = b[n : n+int(l)]
		b = b[n+int(l):]
	}
	bt.rest = b
	bt.read++
	return true, nil
}

// Event copies a RawEvent into an Event.
func (e *RawEvent) Event() Event {
	return Event{
		Time: time.UnixMicro(e.Micros), Kind: e.Kind,
		Outcome: string(e.Fields[0]), User: string(e.Fields[1]), Agent: string(e.Fields[2]),
		Audience: string(e.Fields[3]), Action: string(e.Fields[4]), Rule: string(e.Fields[5]),
		Task: string(e.Fields[6]), TokenID: string(e.Fields[7]),
	}
}
