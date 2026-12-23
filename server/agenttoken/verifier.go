package agenttoken

import (
	"crypto/ed25519"
	"encoding/json"
	"hash/maphash"
	"strings"
	"time"
)

// Error is why a token was refused. Code is short and stable, for logs and
// HTTP answers.
type Error struct{ Code, Message string }

func (e *Error) Error() string { return "agenttoken: " + e.Message }

var (
	ErrMalformed   = &Error{"malformed", "the token is not a well-formed agent token"}
	ErrUnknownKey  = &Error{"unknown_key", "the token was signed with a key this verifier doesn't know"}
	ErrSignature   = &Error{"bad_signature", "the token's signature doesn't match"}
	ErrIssuer      = &Error{"wrong_issuer", "the token comes from another issuer"}
	ErrExpired     = &Error{"expired", "the token has expired"}
	ErrNotYetValid = &Error{"not_yet_valid", "the token was issued in the future"}
	ErrAudience    = &Error{"wrong_audience", "the token was issued for another tool"}
	ErrRevoked     = &Error{"revoked", "the token has been revoked"}
)

// MaxTokenLen is the longest token the verifier reads. Real tokens are about 600 bytes.
const MaxTokenLen = 4096

// Config sets up a Verifier.
type Config struct {
	Issuer string // the only iss accepted
	Keys   KeySource
	// Leeway allows for clock differences between issuer and verifier. Default 5 s.
	Leeway time.Duration
	// CacheSize is how many checked tokens to remember. Default 1<<20; negative turns the cache off.
	CacheSize int
	Now       func() time.Time
}

// Verifier checks agent tokens. It is safe for concurrent use.
type Verifier struct {
	issuer string
	keys   KeySource
	leeway int64
	now    func() time.Time
	cache  *cache
	rev    revocations
}

func NewVerifier(cfg Config) *Verifier {
	v := &Verifier{issuer: cfg.Issuer, keys: cfg.Keys, leeway: 5, now: cfg.Now}
	if cfg.Leeway > 0 {
		v.leeway = int64(cfg.Leeway / time.Second)
	}
	if v.now == nil {
		v.now = time.Now
	}
	switch {
	case cfg.CacheSize == 0:
		v.cache = newCache(1 << 20)
	case cfg.CacheSize > 0:
		v.cache = newCache(cfg.CacheSize)
	}
	v.rev.init()
	return v
}

// Verify checks a token for use at audience and returns its claims.
func (v *Verifier) Verify(token, audience string) (Claims, error) {
	c, _, err := v.verify(token, audience)
	return c, err
}

// verify also says whether the token was in the cache.
func (v *Verifier) verify(token, audience string) (_ Claims, cached bool, _ error) {
	now := v.now().Unix()
	if v.cache == nil {
		c, err := v.check(token, now)
		if err != nil {
			return Claims{}, false, err
		}
		c, err = v.finish(&c, audience)
		return c, false, err
	}

	h := maphash.String(v.cache.seed, token)
	if e := v.cache.get(h, token); e != nil {
		c := &e.claims
		if now >= c.ExpiresAt+v.leeway {
			return Claims{}, true, ErrExpired
		}
		if c.Audience != audience {
			return Claims{}, true, ErrAudience
		}
		// Revocations since this entry was last checked: look it up again.
		if epoch := v.rev.epoch.Load(); e.epoch.Load() != epoch {
			if v.rev.revoked(c) {
				return Claims{}, true, ErrRevoked
			}
			e.epoch.Store(epoch)
		}
		return *c, true, nil
	}

	epoch := v.rev.epoch.Load() // before the revocation check, so a revoke racing it forces a recheck
	c, err := v.check(token, now)
	if err != nil {
		return Claims{}, false, err
	}
	if v.rev.revoked(&c) {
		return Claims{}, false, ErrRevoked
	}
	e := &entry{token: token, claims: c}
	e.epoch.Store(epoch)
	v.cache.put(h, e, now)
	if c.Audience != audience {
		return Claims{}, false, ErrAudience
	}
	return c, false, nil
}

func (v *Verifier) finish(c *Claims, audience string) (Claims, error) {
	if v.rev.revoked(c) {
		return Claims{}, ErrRevoked
	}
	if c.Audience != audience {
		return Claims{}, ErrAudience
	}
	return *c, nil
}

// Authentic checks a token's signature, issuer and times, but not its
// audience or whether it was revoked. It is for revoking a token, which
// anyone holding it may do (RFC 7009).
func (v *Verifier) Authentic(token string) (Claims, error) { return v.check(token, v.now().Unix()) }

// check does the full work: parse, signature, issuer, times.
func (v *Verifier) check(token string, now int64) (Claims, error) {
	if len(token) > MaxTokenLen {
		return Claims{}, ErrMalformed
	}
	dot1 := strings.IndexByte(token, '.')
	dot2 := strings.LastIndexByte(token, '.')
	if dot1 <= 0 || dot2 == dot1 {
		return Claims{}, ErrMalformed
	}
	var hdr struct{ Alg, Kid, Typ string }
	if raw, err := b64.DecodeString(token[:dot1]); err != nil || json.Unmarshal(raw, &hdr) != nil {
		return Claims{}, ErrMalformed
	}
	if hdr.Alg != "EdDSA" || hdr.Typ != "at+jwt" {
		return Claims{}, ErrMalformed
	}
	pub, ok := v.keys.PublicKey(hdr.Kid)
	if !ok {
		return Claims{}, ErrUnknownKey
	}
	sig, err := b64.DecodeString(token[dot2+1:])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return Claims{}, ErrMalformed
	}
	if !ed25519.Verify(pub, []byte(token[:dot2]), sig) {
		return Claims{}, ErrSignature
	}
	var c Claims
	if raw, err := b64.DecodeString(token[dot1+1 : dot2]); err != nil || json.Unmarshal(raw, &c) != nil {
		return Claims{}, ErrMalformed
	}
	if c.Subject == "" || c.Actor.Subject == "" || c.Audience == "" || c.ID == "" || c.ExpiresAt == 0 {
		return Claims{}, ErrMalformed
	}
	if c.Issuer != v.issuer {
		return Claims{}, ErrIssuer
	}
	if now >= c.ExpiresAt+v.leeway {
		return Claims{}, ErrExpired
	}
	if c.IssuedAt > now+v.leeway {
		return Claims{}, ErrNotYetValid
	}
	return c, nil
}

// Sweep forgets expired tokens and revocations. Run it every minute or so.
func (v *Verifier) Sweep() {
	now := v.now().Unix()
	v.rev.sweep(now, int64(DefaultTTL/time.Second)+v.leeway)
	if v.cache != nil {
		v.cache.sweep(now - v.leeway)
	}
}

// SweepEvery runs Sweep on a timer until stop is closed.
func (v *Verifier) SweepEvery(every time.Duration, stop <-chan struct{}) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			v.Sweep()
		}
	}
}
