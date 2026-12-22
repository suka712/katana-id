// Package workloadtest is a SPIFFE trust domain for tests: it signs SVIDs and
// serves its bundle.
package workloadtest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/spiffe/go-spiffe/v2/bundle/spiffebundle"
	"github.com/spiffe/go-spiffe/v2/federation"
	"github.com/spiffe/go-spiffe/v2/spiffeid"
)

type Domain struct {
	t      testing.TB
	key    *ecdsa.PrivateKey
	bundle *spiffebundle.Bundle
	srv    *httptest.Server
	down   atomic.Bool
}

// New starts a trust domain with one signing key, "k1".
func New(t testing.TB, name string) *Domain {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	td := spiffeid.RequireTrustDomainFromString(name)
	d := &Domain{t: t, key: key, bundle: spiffebundle.New(td)}
	if err := d.bundle.AddJWTAuthority("k1", key.Public()); err != nil {
		t.Fatal(err)
	}
	serve, err := federation.NewHandler(td, d.bundle)
	if err != nil {
		t.Fatal(err)
	}
	d.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d.down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		serve.ServeHTTP(w, r)
	}))
	t.Cleanup(d.srv.Close)
	return d
}

// Down makes the bundle unavailable, or available again.
func (d *Domain) Down(down bool) { d.down.Store(down) }

// Spec is the domain's part of SPIFFE_BUNDLES, and Trust the option that has
// its server's certificate accepted.
func (d *Domain) Spec() string { return d.bundle.TrustDomain().Name() + "=" + d.srv.URL }

func (d *Domain) Trust() federation.FetchOption {
	roots := x509.NewCertPool()
	roots.AddCert(d.srv.Certificate())
	return federation.WithWebPKIRoots(roots)
}

// SVID signs a JWT-SVID for a workload, good for ttl.
func (d *Domain) SVID(id string, ttl time.Duration, audience ...string) string {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: d.key, KeyID: "k1"}}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		d.t.Fatal(err)
	}
	now := time.Now()
	token, err := jwt.Signed(signer).Claims(jwt.Claims{
		Subject: id, Audience: audience, IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(ttl)),
	}).Serialize()
	if err != nil {
		d.t.Fatal(err)
	}
	return token
}
