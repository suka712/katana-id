package ratelimit

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
)

// SyncEvery is how often a node reports what it used, by default.
const SyncEvery = 100 * time.Millisecond

// maxMessage keeps each report well under NATS's default 1 MB payload.
const maxMessage = 256 << 10

// Syncer shares a limiter's usage with every other node in its group, over
// plain NATS: a report lost in transit only lets that much more through.
type Syncer struct {
	lim     *Limiter
	nc      *nats.Conn
	subject string
	node    string
	sub     *nats.Subscription
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once

	sent, received, bad atomic.Uint64
}

// SyncStats count reports.
type SyncStats struct {
	Sent     uint64 // reports published
	Received uint64 // reports from other nodes applied
	Bad      uint64 // reports that couldn't be read
}

// Sync starts sharing lim's usage with the other nodes of group (nodes
// that should enforce the same limits together, such as one tool's
// verifiers), every every (SyncEvery if 0).
func Sync(nc *nats.Conn, lim *Limiter, group string, every time.Duration) (*Syncer, error) {
	if group == "" || strings.ContainsFunc(group, func(r rune) bool {
		return !(r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) {
		return nil, fmt.Errorf("ratelimit: sync group %q: use letters, digits, - and _", group)
	}
	if every == 0 {
		every = SyncEvery
	}
	id := make([]byte, 8)
	rand.Read(id)
	s := &Syncer{lim: lim, nc: nc, subject: "katana.ratelimit." + group, node: hex.EncodeToString(id), stop: make(chan struct{}), done: make(chan struct{})}
	sub, err := nc.Subscribe(s.subject, s.receive)
	if err != nil {
		return nil, err
	}
	sub.SetPendingLimits(-1, 256<<20)
	s.sub = sub
	go s.run(every)
	return s, nil
}

// Stats returns the counts so far.
func (s *Syncer) Stats() SyncStats {
	return SyncStats{Sent: s.sent.Load(), Received: s.received.Load(), Bad: s.bad.Load()}
}

// Close sends a last report, waiting at most a second for the bus, and
// stops.
func (s *Syncer) Close() {
	s.once.Do(func() { close(s.stop) })
	<-s.done
	s.sub.Unsubscribe()
}

func (s *Syncer) run(every time.Duration) {
	defer close(s.done)
	t := time.NewTicker(every)
	defer t.Stop()
	var buf []Usage
	for {
		select {
		case <-t.C:
		case <-s.stop:
			s.report(buf)
			s.nc.FlushTimeout(time.Second) // the last report is worth a second, not a stall
			return
		}
		buf = s.report(buf)
	}
}

// A report: "KR" 1, uvarint len + node, then until the end, entries of
// uvarint len + user, uvarint len + agent, uvarint tokens.
func (s *Syncer) report(buf []Usage) []Usage {
	buf = s.lim.Take(buf[:0])
	msg := s.header()
	for _, u := range buf {
		msg = appendString(msg, u.User)
		msg = appendString(msg, u.Agent)
		msg = binary.AppendUvarint(msg, uint64(u.Tokens))
		if len(msg) >= maxMessage {
			s.publish(msg)
			msg = s.header()
		}
	}
	if len(msg) > len(s.header()) {
		s.publish(msg)
	}
	return buf
}

func (s *Syncer) header() []byte {
	return appendString([]byte{'K', 'R', 1}, s.node)
}

func (s *Syncer) publish(msg []byte) {
	if err := s.nc.Publish(s.subject, msg); err != nil {
		log.Printf("ratelimit: report not sent: %v", err)
		return
	}
	s.sent.Add(1)
}

func (s *Syncer) receive(m *nats.Msg) {
	node, entries, err := header(m.Data)
	if err != nil {
		s.bad.Add(1)
		return
	}
	if string(node) == s.node {
		return
	}
	// Check the whole report before charging any of it.
	if err := each(entries, func([]byte, []byte, uint32) {}); err != nil {
		s.bad.Add(1)
		return
	}
	now := s.lim.now().UnixNano()
	each(entries, func(user, agent []byte, tokens uint32) { s.lim.charge(user, agent, tokens, now) })
	s.received.Add(1)
}

// header reads a report's node, and returns the entries after it.
func header(b []byte) (node, entries []byte, err error) {
	if len(b) < 3 || b[0] != 'K' || b[1] != 'R' || b[2] != 1 {
		return nil, nil, errBad
	}
	node, entries, ok := readBytes(b[3:])
	if !ok {
		return nil, nil, errBad
	}
	return node, entries, nil
}

// each calls f with every entry, its names still in b.
func each(b []byte, f func(user, agent []byte, tokens uint32)) error {
	for len(b) > 0 {
		user, rest, ok := readBytes(b)
		if !ok {
			return errBad
		}
		agent, rest, ok := readBytes(rest)
		if !ok {
			return errBad
		}
		n, k := binary.Uvarint(rest)
		if k <= 0 || n > 1<<32-1 {
			return errBad
		}
		f(user, agent, uint32(n))
		b = rest[k:]
	}
	return nil
}

// decode reads a whole report, for tests.
func decode(b []byte) (string, []Usage, error) {
	node, entries, err := header(b)
	if err != nil {
		return "", nil, err
	}
	var us []Usage
	err = each(entries, func(user, agent []byte, tokens uint32) {
		us = append(us, Usage{User: string(user), Agent: string(agent), Tokens: tokens})
	})
	return string(node), us, err
}

var errBad = errors.New("ratelimit: malformed report")

func appendString(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

func readBytes(b []byte) (field, rest []byte, ok bool) {
	l, n := binary.Uvarint(b)
	if n <= 0 || uint64(len(b)-n) < l {
		return nil, nil, false
	}
	return b[n : n+int(l)], b[n+int(l):], true
}
