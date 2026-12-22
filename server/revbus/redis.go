package revbus

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// RedisStream is the Redis stream that carries revocations between replicas.
const RedisStream = "katana:revocations"

// Redis puts revocations on the stream that the server's replicas follow.
type Redis struct {
	*sender
	rdb *redis.Client
}

func NewRedis(rdb *redis.Client) *Redis {
	p := &Redis{rdb: rdb}
	p.sender = newSender(p.Publish)
	return p
}

// Publish adds r to the stream, and drops what is past Retention from it.
func (p *Redis) Publish(ctx context.Context, r agenttoken.Revocation) error {
	if r.ID == "" {
		return errors.New("revbus: a revocation needs an id")
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return p.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: RedisStream,
		MinID:  strconv.FormatInt(time.Now().Add(-Retention).UnixMilli(), 10),
		Approx: true,
		Values: []any{"r", data},
	}).Err()
}

// Recent reads the revocations made since a time from the durable record.
type Recent func(ctx context.Context, since time.Time) ([]agenttoken.Revocation, error)

const (
	block      = time.Second            // how long one read waits for news
	blockGrace = 500 * time.Millisecond // and how much later Redis counts as gone
	pollEvery  = time.Second            // reads of the durable record while Redis is gone
	// overlap makes each read of the record start a little before the last
	// one: a transaction may commit after a later one was read.
	overlap = 10 * time.Second
)

// RedisFollower applies the replicas' revocations to a verifier.
type RedisFollower struct {
	rdb     *redis.Client
	recent  Recent
	v       *agenttoken.Verifier
	onApply func(agenttoken.Revocation)

	ready     chan struct{}
	readyOnce sync.Once
	applied   atomic.Uint64
	downSince atomic.Int64 // Unix nanoseconds; 0 while Redis answers

	seen   map[string]time.Time // ids applied, and when: only run uses it
	pruned time.Time
	readTo time.Time // the record has been read up to here
}

// FollowRedis applies every revocation that may still matter to v, then each
// new one as it arrives, until ctx ends. While Redis can't be reached it reads
// the durable record every second instead, so revocations take effect a
// little later rather than not at all; it fails only if the record can't be
// read to begin with. onApply, if not nil, runs right after each revocation
// takes effect, once for each.
func FollowRedis(ctx context.Context, rdb *redis.Client, recent Recent, v *agenttoken.Verifier, onApply func(agenttoken.Revocation)) (*RedisFollower, error) {
	f := &RedisFollower{rdb: rdb, recent: recent, v: v, onApply: onApply, ready: make(chan struct{}), seen: map[string]time.Time{}}
	if err := f.readRecord(ctx); err != nil {
		return nil, err
	}
	go f.run(ctx)
	return f, nil
}

// Ready is closed once the follower has caught up, with Redis or without.
func (f *RedisFollower) Ready() <-chan struct{} { return f.ready }

// Applied counts the revocations applied so far.
func (f *RedisFollower) Applied() uint64 { return f.applied.Load() }

// Down is how long Redis hasn't answered; 0 while it does.
func (f *RedisFollower) Down() time.Duration {
	since := f.downSince.Load()
	if since == 0 {
		return 0
	}
	return time.Since(time.Unix(0, since))
}

func (f *RedisFollower) run(ctx context.Context) {
	// Always from the start after an outage: a Redis that came back empty, or
	// a replica of it with another clock, may hand out ids below the last one.
	const start = "0"
	last := start
	for ctx.Err() == nil {
		msgs, err := f.read(ctx, last)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if f.downSince.CompareAndSwap(0, time.Now().UnixNano()) {
				slog.Warn("revbus: Redis is gone; reading revocations from the database until it is back", "err", err)
			}
			last = start
			if err := f.readRecord(ctx); err != nil {
				slog.Warn("revbus: read revocations from the database", "err", err)
			} else {
				f.markReady()
			}
			select {
			case <-time.After(pollEvery):
			case <-ctx.Done():
			}
			continue
		}
		for _, m := range msgs {
			last = m.ID
			var r agenttoken.Revocation
			data, _ := m.Values["r"].(string)
			if err := json.Unmarshal([]byte(data), &r); err != nil {
				slog.Error("revbus: skipping a malformed revocation", "stream_id", m.ID, "err", err)
				continue
			}
			f.apply(r)
		}
		if f.downSince.Load() != 0 {
			// Once more, for what was recorded just before Redis came back.
			if err := f.readRecord(ctx); err != nil {
				slog.Warn("revbus: read revocations from the database", "err", err)
				continue
			}
			f.downSince.Store(0)
			slog.Info("revbus: Redis is back")
		}
		if len(msgs) == 0 {
			f.markReady()
		}
	}
}

// read returns the entries after last, waiting a while for one if there are
// none, except on the first read.
func (f *RedisFollower) read(ctx context.Context, last string) ([]redis.XMessage, error) {
	args := &redis.XReadArgs{Streams: []string{RedisStream, last}, Count: 1000, Block: block}
	select {
	case <-f.ready:
	default:
		args.Block = -1 // don't wait: an empty answer means caught up
	}
	ctx, cancel := context.WithTimeout(ctx, block+blockGrace)
	defer cancel()
	res, err := f.rdb.XRead(ctx, args).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil || len(res) == 0 {
		return nil, err
	}
	return res[0].Messages, nil
}

func (f *RedisFollower) readRecord(ctx context.Context) error {
	now := time.Now()
	since := now.Add(-Retention)
	if t := f.readTo.Add(-overlap); t.After(since) {
		since = t
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rs, err := f.recent(ctx, since)
	if err != nil {
		return err
	}
	for _, r := range rs {
		f.apply(r)
	}
	f.readTo = now
	return nil
}

func (f *RedisFollower) apply(r agenttoken.Revocation) {
	if _, ok := f.seen[r.ID]; ok {
		return
	}
	if err := f.v.Apply(r); err != nil {
		slog.Error("revbus: skipping a revocation", "id", r.ID, "err", err)
		return
	}
	now := time.Now()
	f.seen[r.ID] = now
	f.applied.Add(1)
	if f.onApply != nil {
		f.onApply(r)
	}
	if now.Sub(f.pruned) > time.Minute {
		f.pruned = now
		for id, at := range f.seen {
			if now.Sub(at) > 2*Retention {
				delete(f.seen, id)
			}
		}
	}
}

func (f *RedisFollower) markReady() { f.readyOnce.Do(func() { close(f.ready) }) }
