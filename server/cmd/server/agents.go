package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/redis/go-redis/v9"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/config"
	"gitlab.com/nauri/katana-id/server/internal/features/agents"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
	"gitlab.com/nauri/katana-id/server/internal/natsembed"
	"gitlab.com/nauri/katana-id/server/internal/obs"
	"gitlab.com/nauri/katana-id/server/internal/workload"
	"gitlab.com/nauri/katana-id/server/revbus"
)

const (
	keyLife = 24 * time.Hour
	// A retired key stays published for the token life, the leeway and the
	// five minutes verifiers may cache the JWKS, with room to spare.
	keyKeep = 15 * time.Minute
)

type agentAuth struct {
	*agents.Handler
	keys  *agenttoken.Keyring
	feed  *revbus.Feed
	close func()
}

// newAgentAuth sets up the issuer, the server's own verifier and the buses
// that carry revocations.
//
// With Redis, this is one of several replicas: they have the same signing
// keys, worked out from the shared secret, and hear of each other's
// revocations through Redis. NATS then only serves verifiers beside the tools,
// if there are any. Without Redis, the server's verifier follows NATS, by
// default one inside this process.
func newAgentAuth(ctx context.Context, env *config.Env, pool *pgxpool.Pool, rdb *redis.Client, sessionEmail func(*http.Request) (string, bool), metrics *obs.Metrics) (_ agentAuth, err error) {
	keys, err := newKeyring(env.SigningSecret)
	if err != nil {
		return agentAuth{}, err
	}
	verifier := agenttoken.NewVerifier(agenttoken.Config{Issuer: env.IssuerURL, Keys: keys})
	go verifier.SweepEvery(time.Minute, nil)
	h := agents.NewHandler(pool, sessionEmail, &agenttoken.Issuer{Name: env.IssuerURL, Keys: keys}, verifier)
	h.Revoked = metrics.Revoked
	// Whatever takes effect here goes on the public feed.
	feed := &revbus.Feed{Client: func(r *http.Request) string { return httputil.ClientIP(r, env.TrustedProxies) }}
	metrics.Feed(feed.Open)
	applied := func(r agenttoken.Revocation) {
		metrics.Applied(r)
		feed.Add(r)
	}

	ctx, cancel := context.WithCancel(ctx)
	closers := []func(){cancel}
	shutdown := func() { // last opened, first closed
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i]()
		}
	}
	defer func() {
		if err != nil {
			shutdown()
		}
	}()

	if env.SPIFFEBundles != "" {
		h.Workloads, err = workload.New(ctx, env.IssuerURL, env.SPIFFEBundles)
		if err != nil {
			return agentAuth{}, fmt.Errorf("SPIFFE_BUNDLES: %w", err)
		}
	}
	if rdb != nil {
		replicas := revbus.NewRedis(rdb)
		closers = append(closers, flush(replicas.Close))
		h.Buses = append(h.Buses, replicas)
		follower, err := revbus.FollowRedis(ctx, rdb, h.Recent, verifier, applied)
		if err != nil {
			return agentAuth{}, fmt.Errorf("read recent revocations: %w", err)
		}
		metrics.BusDown(follower.Down)
		select {
		case <-follower.Ready():
		case <-time.After(30 * time.Second):
			return agentAuth{}, errors.New("revocations: not caught up after 30s")
		}
	}
	if rdb == nil || env.NatsURL != "" {
		nc, closeNATS, err := connectNATS(env.NatsURL)
		if err != nil {
			return agentAuth{}, fmt.Errorf("revocation bus: %w", err)
		}
		closers = append(closers, closeNATS)
		pub, err := revbus.NewPublisher(ctx, nc, revbus.StreamOptions{})
		if err != nil {
			return agentAuth{}, fmt.Errorf("revocation bus: %w", err)
		}
		closers = append(closers, flush(pub.Close))
		h.Buses = append(h.Buses, pub)
		if rdb == nil {
			follower, err := revbus.Follow(ctx, nc, verifier, applied)
			if err != nil {
				return agentAuth{}, fmt.Errorf("revocation bus: %w", err)
			}
			metrics.BusDown(follower.Down)
		}
	}
	// This server may have stopped with revocations still waiting to go out.
	for _, bus := range h.Buses {
		n, err := h.Resync(ctx, bus, revbus.Retention)
		if err != nil {
			return agentAuth{}, fmt.Errorf("resync revocations: %w", err)
		}
		slog.Info("revocation bus up", "bus", fmt.Sprintf("%T", bus), "published_again", n)
	}
	// The feed has to be whole before the first verifier connects, and the
	// in-process bus may still be handing some of these over.
	recent, err := h.Recent(ctx, time.Now().Add(-revbus.Retention))
	if err != nil {
		return agentAuth{}, fmt.Errorf("read recent revocations: %w", err)
	}
	for _, r := range recent {
		feed.Add(r)
	}
	return agentAuth{Handler: h, keys: keys, feed: feed, close: shutdown}, nil
}

// newKeyring works the signing keys out from secret, or makes random ones if
// there is none: then a restart makes new ones, and tokens signed before it
// stop verifying.
func newKeyring(secret string) (*agenttoken.Keyring, error) {
	if secret != "" {
		return agenttoken.NewSharedKeyring([]byte(secret), keyLife, keyKeep)
	}
	keys, err := agenttoken.NewKeyring(keyKeep)
	if err != nil {
		return nil, err
	}
	go keys.RotateEvery(keyLife, nil, func(err error) { slog.Error("rotate agent token keys", "err", err) })
	return keys, nil
}

// connectNATS connects to the cluster at url, or starts a server in this
// process if there is none.
func connectNATS(url string) (_ *nats.Conn, stop func(), _ error) {
	if url != "" {
		nc, err := nats.Connect(url, nats.Name("katana-server"), nats.MaxReconnects(-1), nats.RetryOnFailedConnect(true))
		if err != nil {
			return nil, nil, err
		}
		return nc, nc.Close, nil
	}
	ns, err := natsembed.Start(natsembed.Options{})
	if err != nil {
		return nil, nil, err
	}
	nc, err := ns.Connect(nats.Name("katana-server"))
	if err != nil {
		ns.Close()
		return nil, nil, err
	}
	return nc, func() { nc.Close(); ns.Close() }, nil
}

// flush gives a bus a few seconds to send what is still queued.
func flush(closeBus func(context.Context)) func() {
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		closeBus(ctx)
	}
}
