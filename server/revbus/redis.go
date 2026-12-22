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
	block      = 500 * time.Millisecond // how long one read waits for news
	blockGrace = 250 * time.Millisecond // and how much later Redis counts as gone
	probeEvery = 250 * time.Millisecond // looks for Redis while it is gone
	pollEvery  = 250 * time.Millisecond // and reads of the durable record meanwhile
	// overlap makes each read of the record start a little before the last
	// one: a transaction may commit after a later one was read.
	overlap = 10 * time.Second
)

// RedisFollower applies the replicas' revocations to a verifier.
type RedisFollower struct {
	*applier
	rdb    *redis.Client
	recent Recent

	ready     chan struct{}
	readyOnce sync.Once
	downSince atomic.Int64 // Unix nanoseconds; 0 while Redis answers
	readTo    time.Time    // the record has been read up to here
}

// FollowRedis applies every revocation that may still matter to v, then each
// new one as it arrives, until ctx ends. While Redis can't be reached it reads
// the durable record four times a second instead, so revocations still take
// effect within a second; it fails only if the record can't be read to begin
// with. onApply, if not nil, runs right after each revocation takes effect,
// once for each.
func FollowRedis(ctx context.Context, rdb *redis.Client, recent Recent, v *agenttoken.Verifier, onApply func(agenttoken.Revocation)) (*RedisFollower, error) {
	f := &RedisFollower{applier: newApplier(v, onApply), rdb: rdb, recent: recent, ready: make(chan struct{})}
	if err := f.readRecord(ctx); err != nil {
		return nil, err
	}
	go func() {
		for ctx.Err() == nil {
			err := f.withRedis(ctx)
			if ctx.Err() == nil {
				slog.Warn("revbus: Redis is gone; reading revocations from the database until it is back", "err", err)
				f.withoutRedis(ctx)
			}
		}
	}()
	return f, nil
}

// Ready is closed once the follower has caught up, with Redis or without.
func (f *RedisFollower) Ready() <-chan struct{} { return f.ready }

// Down is how long Redis hasn't answered; 0 while it does.
func (f *RedisFollower) Down() time.Duration {
	since := f.downSince.Load()
	if since == 0 {
		return 0
	}
	return time.Since(time.Unix(0, since))
}

// withRedis follows the stream until Redis stops answering. It starts from
// the beginning each time: a Redis that came back empty, or a replica of it
// with another clock, may hand out ids below the last one seen.
func (f *RedisFollower) withRedis(ctx context.Context) error {
	last, wait := "0", time.Duration(-1) // the first read doesn't wait
	for {
		msgs, err := f.read(ctx, last, wait)
		if err != nil {
			return err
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
		if len(msgs) > 0 {
			continue // there may be more
		}
		if wait = block; f.downSince.Load() != 0 {
			// Once more, for what was recorded just before Redis came back.
			if err := f.readRecord(ctx); err != nil {
				return err
			}
			f.downSince.Store(0)
			slog.Info("revbus: Redis is back")
		}
		f.markReady()
	}
}

// withoutRedis reads the durable record until Redis answers again.
func (f *RedisFollower) withoutRedis(ctx context.Context) {
	f.downSince.CompareAndSwap(0, time.Now().UnixNano())
	// Apart from the reads: looking for a host that is gone can take a while.
	back := make(chan struct{})
	go func() {
		defer close(back)
		for ctx.Err() == nil {
			pctx, cancel := context.WithTimeout(ctx, time.Second)
			err := f.rdb.Ping(pctx).Err()
			cancel()
			if err == nil {
				return
			}
			sleep(ctx, probeEvery)
		}
	}()
	for {
		if err := f.readRecord(ctx); err == nil {
			f.markReady()
		} else if ctx.Err() == nil {
			slog.Warn("revbus: read revocations from the database", "err", err)
		}
		select {
		case <-back:
			return
		case <-time.After(pollEvery):
		}
	}
}

// read returns the entries after last, waiting for one if there are none and
// wait isn't negative.
func (f *RedisFollower) read(ctx context.Context, last string, wait time.Duration) ([]redis.XMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, block+blockGrace)
	defer cancel()
	res, err := f.rdb.XRead(ctx, &redis.XReadArgs{Streams: []string{RedisStream, last}, Count: 1000, Block: wait}).Result()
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

func (f *RedisFollower) markReady() { f.readyOnce.Do(func() { close(f.ready) }) }

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}
