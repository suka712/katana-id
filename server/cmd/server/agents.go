package main

import (
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/features/agents"
)

type agentAuth struct {
	*agents.Handler
	keys *agenttoken.Keyring
}

// newAgentAuth sets up the issuer and the server's own verifier. Keys live in
// memory and rotate daily: a restart makes new ones, and tokens signed before
// it stop verifying (they'd be gone within five minutes anyway).
func newAgentAuth(pool *pgxpool.Pool, sessionEmail func(*http.Request) (string, bool), issuerURL string) agentAuth {
	// A retired key stays published for the token life, the leeway and the
	// five minutes verifiers may cache the JWKS, with room to spare.
	keys, err := agenttoken.NewKeyring(15 * time.Minute)
	if err != nil {
		log.Fatal(err)
	}
	go keys.RotateEvery(24*time.Hour, nil, func(err error) { log.Printf("rotate agent token keys: %v", err) })

	verifier := agenttoken.NewVerifier(agenttoken.Config{Issuer: issuerURL, Keys: keys})
	go verifier.SweepEvery(time.Minute, nil)

	issuer := &agenttoken.Issuer{Name: issuerURL, Keys: keys}
	return agentAuth{Handler: agents.NewHandler(pool, sessionEmail, issuer, verifier), keys: keys}
}
