// Package workload checks which workload is calling, by its SPIFFE JWT-SVID: a
// short-lived JWT that the platform it runs on signs for it, so it needs no
// secret of its own.
package workload

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/spiffe/go-spiffe/v2/bundle/jwtbundle"
	"github.com/spiffe/go-spiffe/v2/bundle/spiffebundle"
	"github.com/spiffe/go-spiffe/v2/federation"
	"github.com/spiffe/go-spiffe/v2/spiffeid"
	"github.com/spiffe/go-spiffe/v2/svid/jwtsvid"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

const maxIDLen = 512

// Verifier trusts the workloads of some trust domains. A nil one trusts none.
type Verifier struct {
	audience string
	mu       sync.RWMutex
	bundles  map[spiffeid.TrustDomain]*spiffebundle.Bundle // nil until first fetched
}

// New trusts the domains in spec, "acme.com=https://spire.acme.com:8443" with
// commas in between. It fetches each one's bundle, the public keys its SVIDs
// are signed with, and keeps fetching until ctx ends. A domain that can't be
// reached holds nothing up: its workloads are refused until it can.
//
// audience is what an SVID has to be meant for: this server's issuer URL.
func New(ctx context.Context, audience, spec string, opts ...federation.FetchOption) (*Verifier, error) {
	v := &Verifier{audience: audience, bundles: map[spiffeid.TrustDomain]*spiffebundle.Bundle{}}
	urls := map[spiffeid.TrustDomain]string{}
	for entry := range strings.SplitSeq(spec, ",") {
		name, at, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok {
			return nil, fmt.Errorf("%q is not <trust domain>=<https URL>", entry)
		}
		td, err := spiffeid.TrustDomainFromString(name)
		if err != nil {
			return nil, err
		}
		if u, err := url.Parse(at); err != nil || u.Scheme != "https" || u.Host == "" {
			return nil, fmt.Errorf("%s: its bundle has to come from an https URL", td.Name())
		}
		if _, twice := urls[td]; twice {
			return nil, fmt.Errorf("%s is there twice", td.Name())
		}
		urls[td], v.bundles[td] = at, nil
	}
	for td, at := range urls {
		go federation.WatchBundle(ctx, td, at, &watcher{v: v, td: td}, opts...)
	}
	return v, nil
}

// Accepts says why a grant can't name this workload, or nil if it can.
func (v *Verifier) Accepts(id string) error {
	if v == nil {
		return errors.New("this server trusts no SPIFFE trust domain")
	}
	if len(id) > maxIDLen {
		return fmt.Errorf("a SPIFFE ID here has at most %d characters", maxIDLen)
	}
	parsed, err := spiffeid.FromString(id)
	if err != nil || parsed.Path() == "" {
		return errors.New("must be a workload's SPIFFE ID, such as spiffe://acme.com/scheduler")
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if _, ok := v.bundles[parsed.TrustDomain()]; !ok {
		return fmt.Errorf("this server doesn't trust the domain %s", parsed.TrustDomain().Name())
	}
	return nil
}

// Check returns the SPIFFE ID that a JWT-SVID proves, for
// agenttoken.WithWorkloads.
func (v *Verifier) Check(_ context.Context, token string) (string, error) {
	if v == nil {
		return "", fmt.Errorf("%w: no SPIFFE trust domain is set up", agenttoken.ErrWorkloadUnknowable)
	}
	svid, err := jwtsvid.ParseAndValidate(token, v, []string{v.audience})
	if err == nil {
		return svid.ID.String(), nil
	}
	// The library doesn't tell a bad token from a bundle we don't have yet.
	if claimed, perr := jwtsvid.ParseInsecure(token, []string{v.audience}); perr == nil && v.waiting(claimed.ID.TrustDomain()) {
		return "", fmt.Errorf("%w: no bundle yet for %s", agenttoken.ErrWorkloadUnknowable, claimed.ID.TrustDomain().Name())
	}
	return "", err
}

func (v *Verifier) waiting(td spiffeid.TrustDomain) bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	b, trusted := v.bundles[td]
	return trusted && b == nil
}

// GetJWTBundleForTrustDomain makes v a jwtbundle.Source.
func (v *Verifier) GetJWTBundleForTrustDomain(td spiffeid.TrustDomain) (*jwtbundle.Bundle, error) {
	v.mu.RLock()
	b := v.bundles[td]
	v.mu.RUnlock()
	if b == nil {
		return nil, fmt.Errorf("no bundle for %s", td.Name())
	}
	return b.GetJWTBundleForTrustDomain(td)
}

// watcher keeps one trust domain's bundle fresh. If its server goes away, the
// last bundle stays: its keys are still that domain's as far as anyone knows.
type watcher struct {
	v      *Verifier
	td     spiffeid.TrustDomain
	failed bool
}

func (w *watcher) NextRefresh(hint time.Duration) time.Duration {
	if w.failed {
		w.failed = false
		return 10 * time.Second
	}
	if hint == 0 {
		hint = 5 * time.Minute // what the SPIFFE standard suggests
	}
	return min(max(hint, 10*time.Second), time.Hour)
}

func (w *watcher) OnUpdate(b *spiffebundle.Bundle) {
	w.v.mu.Lock()
	w.v.bundles[w.td] = b
	w.v.mu.Unlock()
	slog.Info("SPIFFE bundle", "trust_domain", w.td.Name(), "jwt_keys", len(b.JWTAuthorities()))
}

func (w *watcher) OnError(err error) {
	w.failed = true
	slog.Warn("SPIFFE bundle: can't fetch", "trust_domain", w.td.Name(), "err", err)
}
