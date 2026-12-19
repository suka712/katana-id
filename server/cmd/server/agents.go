package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/features/activity"
	"gitlab.com/nauri/katana-id/server/internal/features/agents"
	"gitlab.com/nauri/katana-id/server/internal/natsembed"
	"gitlab.com/nauri/katana-id/server/revbus"
)

type agentAuth struct {
	*agents.Handler
	keys     *agenttoken.Keyring
	activity *activity.Hub // what each user's agents are doing, for the console
	close    func()
}

// newAgentAuth sets up the issuer, the server's own verifier and the
// revocation bus. Keys live in memory and rotate daily: a restart makes new
// ones, and tokens signed before it stop verifying (they'd be gone within
// five minutes anyway).
//
// With natsURL empty the bus is a NATS server inside this process, which
// costs nothing extra and is enough for one node. Either way the server's own
// verifier follows the bus, so it also hears revocations made on other nodes.
func newAgentAuth(ctx context.Context, pool *pgxpool.Pool, sessionEmail func(*http.Request) (string, bool), issuerURL, natsURL string) (agentAuth, error) {
	// A retired key stays published for the token life, the leeway and the
	// five minutes verifiers may cache the JWKS, with room to spare.
	keys, err := agenttoken.NewKeyring(15 * time.Minute)
	if err != nil {
		return agentAuth{}, err
	}
	go keys.RotateEvery(24*time.Hour, nil, func(err error) { log.Printf("rotate agent token keys: %v", err) })

	verifier := agenttoken.NewVerifier(agenttoken.Config{Issuer: issuerURL, Keys: keys})
	go verifier.SweepEvery(time.Minute, nil)

	var nc *nats.Conn
	var embedded *natsembed.Server
	if natsURL == "" {
		if embedded, err = natsembed.Start(natsembed.Options{}); err != nil {
			return agentAuth{}, err
		}
		nc, err = embedded.Connect(nats.Name("katana-server"))
	} else {
		nc, err = nats.Connect(natsURL, nats.Name("katana-server"), nats.MaxReconnects(-1), nats.RetryOnFailedConnect(true))
	}
	if err != nil {
		return agentAuth{}, fmt.Errorf("revocation bus: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	shutdown := func() {
		cancel()
		nc.Close()
		if embedded != nil {
			embedded.Close()
		}
	}
	pub, err := revbus.NewPublisher(ctx, nc, revbus.StreamOptions{})
	if err != nil {
		shutdown()
		return agentAuth{}, fmt.Errorf("revocation bus: %w", err)
	}
	if _, err := revbus.Follow(ctx, nc, verifier, nil); err != nil {
		shutdown()
		return agentAuth{}, fmt.Errorf("revocation bus: %w", err)
	}

	issuer := &agenttoken.Issuer{Name: issuerURL, Keys: keys}
	h := agents.NewHandler(pool, sessionEmail, issuer, verifier, pub)
	// The console's live view: this server's own events, and those of
	// katana-verifiers on the same bus.
	hub := activity.NewHub()
	h.RecordTo(hub.Add)
	if _, err := activity.Follow(nc, hub); err != nil {
		shutdown()
		return agentAuth{}, fmt.Errorf("activity: %w", err)
	}
	n, err := h.Resync(ctx, revbus.Retention)
	if err != nil {
		shutdown()
		return agentAuth{}, fmt.Errorf("resync revocations: %w", err)
	}
	log.Printf("revocation bus up (%s); %d recent revocations published again", map[bool]string{true: "in-process NATS", false: natsURL}[natsURL == ""], n)
	return agentAuth{Handler: h, keys: keys, activity: hub, close: func() {
		done, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		pub.Close(done)
		shutdown()
	}}, nil
}
