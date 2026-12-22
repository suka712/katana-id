package agenttoken

import (
	"crypto/sha256"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// Kinds of revocation, from the narrowest to the widest.
const (
	RevokeToken = "token" // one token, by its jti
	RevokeGrant = "grant" // every token one grant gave out
	RevokeAgent = "agent" // every token of one agent acting for one user
	RevokeUser  = "user"  // every token acting for one user
)

// A Revocation refuses agent tokens from the moment a verifier applies it.
// Katana records each one and the revocation bus carries it to every
// verifier, so it is plain JSON.
type Revocation struct {
	ID    string `json:"id"` // unique: the bus drops a repeat, and applying twice changes nothing
	Kind  string `json:"kind"`
	JTI   string `json:"jti,omitempty"`   // kind token
	Grant string `json:"grant,omitempty"` // kind grant
	User  string `json:"sub,omitempty"`   // kinds agent and user
	Agent string `json:"agent,omitempty"` // kind agent
	// Hash stands for the fields above in a Hidden revocation.
	Hash string `json:"hash,omitempty"`
	// At is a Unix time. For a token, when it expires: after that there is
	// nothing left to refuse. For the other kinds, the cutoff: tokens issued
	// at or before it are refused, later ones are not. iat has one-second
	// resolution, so a token issued in the cutoff's own second is refused too.
	At int64 `json:"at"`
	// Made is when Katana recorded it, in Unix milliseconds, for measuring how
	// long it takes to reach a verifier. 0 if unknown; checks never read it.
	Made int64 `json:"made,omitempty"`
}

// Hidden is r with a hash in place of the token, grant, agent or user it
// names. It refuses the same tokens, but only someone who has seen such a
// token can tell whom it is about: the ids are random, so they can't be
// guessed from the hash. That makes it fit to publish.
func (r Revocation) Hidden() Revocation {
	if r.Hash == "" {
		var h [hiddenLen]byte
		switch r.Kind {
		case RevokeToken:
			h = hide(r.Kind, r.JTI, "")
		case RevokeGrant:
			h = hide(r.Kind, r.Grant, "")
		case RevokeAgent:
			h = hide(r.Kind, r.User, r.Agent)
		case RevokeUser:
			h = hide(r.Kind, r.User, "")
		}
		r.Hash = b64.EncodeToString(h[:])
	}
	return Revocation{ID: r.ID, Kind: r.Kind, Hash: r.Hash, At: r.At, Made: r.Made}
}

const hiddenLen = 16

// hide hashes an id, or a user's id and an agent's name.
func hide(kind, id, agent string) (h [hiddenLen]byte) {
	var buf [256]byte
	b := append(append(buf[:0], kind...), 0)
	b = append(append(b, id...), 0)
	sum := sha256.Sum256(append(b, agent...))
	copy(h[:], sum[:])
	return h
}

// Apply makes v refuse what r revokes, from its next check on, cached tokens
// included. An earlier cutoff never undoes a later one.
func (v *Verifier) Apply(r Revocation) error {
	if err := r.valid(); err != nil {
		return err
	}
	rv := &v.rev
	rv.mu.Lock()
	switch {
	case r.Hash != "":
		var h [hiddenLen]byte
		b64.Decode(h[:], []byte(r.Hash)) // valid checked it
		if r.Kind == RevokeToken {
			rv.hiddenTokens[h] = max(rv.hiddenTokens[h], r.At+v.leeway)
		} else {
			later(rv.hidden, h, r.At)
		}
	case r.Kind == RevokeToken:
		rv.tokens[r.JTI] = max(rv.tokens[r.JTI], r.At+v.leeway)
	case r.Kind == RevokeGrant:
		later(rv.grants, r.Grant, r.At)
	case r.Kind == RevokeAgent:
		later(rv.agents, agentKey{r.User, r.Agent}, r.At)
	case r.Kind == RevokeUser:
		later(rv.users, r.User, r.At)
	}
	rv.mu.Unlock()
	rv.epoch.Add(1) // after the write: see Verify
	return nil
}

// Revoke refuses one token from now on. exp is its expiry, after which there
// is nothing left to remember.
func (v *Verifier) Revoke(jti string, exp time.Time) {
	v.Apply(Revocation{Kind: RevokeToken, JTI: jti, At: exp.Unix()})
}

// RevokeUser refuses every token for user issued at or before t.
func (v *Verifier) RevokeUser(user string, t time.Time) {
	v.Apply(Revocation{Kind: RevokeUser, User: user, At: t.Unix()})
}

func (r *Revocation) valid() error {
	ok := r.At > 0
	switch r.Kind {
	case RevokeToken:
		ok = ok && r.JTI != ""
	case RevokeGrant:
		ok = ok && r.Grant != ""
	case RevokeAgent:
		ok = ok && r.User != "" && r.Agent != ""
	case RevokeUser:
		ok = ok && r.User != ""
	default:
		return fmt.Errorf("agenttoken: unknown revocation kind %q", r.Kind)
	}
	if r.Hash != "" {
		h, err := b64.DecodeString(r.Hash)
		ok = r.At > 0 && err == nil && len(h) == hiddenLen
	}
	if !ok {
		return fmt.Errorf("agenttoken: incomplete %s revocation", r.Kind)
	}
	return nil
}

type agentKey struct{ user, agent string }

type revocations struct {
	epoch  atomic.Uint64 // bumped on every revocation
	mu     sync.RWMutex
	tokens map[string]int64   // jti → when it can be forgotten
	grants map[string]int64   // grant → tokens issued at or before this are refused
	agents map[agentKey]int64 // (user, agent) → likewise
	users  map[string]int64   // user → likewise

	// The same for hidden revocations. A kind is part of its hashes.
	hiddenTokens map[[hiddenLen]byte]int64
	hidden       map[[hiddenLen]byte]int64
}

func (r *revocations) init() {
	r.tokens = map[string]int64{}
	r.grants = map[string]int64{}
	r.agents = map[agentKey]int64{}
	r.users = map[string]int64{}
	r.hiddenTokens = map[[hiddenLen]byte]int64{}
	r.hidden = map[[hiddenLen]byte]int64{}
}

func (r *revocations) revoked(c *Claims) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, ok := r.tokens[c.ID]; ok {
		return true
	}
	if t, ok := r.users[c.Subject]; ok && c.IssuedAt <= t {
		return true
	}
	if c.GrantID != "" {
		if t, ok := r.grants[c.GrantID]; ok && c.IssuedAt <= t {
			return true
		}
	}
	if len(r.agents) > 0 {
		if t, ok := r.agents[agentKey{c.Subject, c.Actor.Subject}]; ok && c.IssuedAt <= t {
			return true
		}
	}
	if len(r.hiddenTokens) > 0 {
		if _, ok := r.hiddenTokens[hide(RevokeToken, c.ID, "")]; ok {
			return true
		}
	}
	if len(r.hidden) > 0 {
		for _, h := range [...][hiddenLen]byte{
			hide(RevokeGrant, c.GrantID, ""), hide(RevokeAgent, c.Subject, c.Actor.Subject), hide(RevokeUser, c.Subject, ""),
		} {
			if t, ok := r.hidden[h]; ok && c.IssuedAt <= t {
				return true
			}
		}
	}
	return false
}

// sweep forgets what can no longer refuse anything: a revoked token once it
// has expired, a cutoff once every token from before it has.
func (r *revocations) sweep(now, maxLife int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for jti, until := range r.tokens {
		if now >= until {
			delete(r.tokens, jti)
		}
	}
	for h, until := range r.hiddenTokens {
		if now >= until {
			delete(r.hiddenTokens, h)
		}
	}
	forget(r.hidden, now-maxLife)
	forget(r.grants, now-maxLife)
	forget(r.agents, now-maxLife)
	forget(r.users, now-maxLife)
}

func later[K comparable](m map[K]int64, k K, t int64) {
	if old, ok := m[k]; !ok || t > old {
		m[k] = t
	}
}

func forget[K comparable](m map[K]int64, before int64) {
	for k, t := range m {
		if t <= before {
			delete(m, k)
		}
	}
}
