package agenttoken

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"
)

var b64 = base64.RawURLEncoding

// Key is one Ed25519 signing key.
type Key struct {
	ID     string // RFC 7638 thumbprint
	Public ed25519.PublicKey

	private ed25519.PrivateKey
	header  string // encoded JOSE header, the first part of every token this key signs
}

// NewKey makes a random key.
func NewKey() (*Key, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return newKey(priv), nil
}

// KeyFromSeed rebuilds a key from its 32-byte seed.
func KeyFromSeed(seed []byte) (*Key, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("agenttoken: a key seed is 32 bytes")
	}
	return newKey(ed25519.NewKeyFromSeed(seed)), nil
}

// Seed returns the private seed. Keep it secret.
func (k *Key) Seed() []byte { return k.private.Seed() }

func newKey(priv ed25519.PrivateKey) *Key {
	pub := priv.Public().(ed25519.PublicKey)
	id := thumbprint(pub)
	return &Key{
		ID:      id,
		Public:  pub,
		private: priv,
		header:  b64.EncodeToString([]byte(`{"alg":"EdDSA","kid":"` + id + `","typ":"at+jwt"}`)),
	}
}

// thumbprint is the RFC 7638 key id: SHA-256 over the required members, in order.
func thumbprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256([]byte(`{"crv":"Ed25519","kty":"OKP","x":"` + b64.EncodeToString(pub) + `"}`))
	return b64.EncodeToString(sum[:])
}

// KeySource finds the public key for a key id. Keyring, KeySet and RemoteKeys are KeySources.
type KeySource interface {
	PublicKey(kid string) (ed25519.PublicKey, bool)
}

// Keyring holds the issuer's keys. It signs with the active key and publishes
// three kinds: the active key, the next one (so verifiers that cache the JWKS
// know it before the first token signed with it arrives), and retired keys
// until every token they signed has expired.
type Keyring struct {
	mu      sync.RWMutex
	active  *Key
	next    *Key
	retired []retiredKey
	keep    time.Duration
	jwks    []byte
	now     func() time.Time

	// Set by NewSharedKeyring: the keys follow from the time.
	secret []byte
	every  time.Duration
	turns  time.Time // when the active key stops being the active one
}

type retiredKey struct {
	key   *Key
	until time.Time
}

// NewKeyring makes a keyring with fresh keys. keep is how long a retired key
// stays published: at least the token lifetime plus clock leeway plus how long
// verifiers may cache the JWKS.
func NewKeyring(keep time.Duration) (*Keyring, error) {
	active, err := NewKey()
	if err != nil {
		return nil, err
	}
	return NewKeyringWith(active, keep)
}

// NewKeyringWith makes a keyring whose active key is the one given.
func NewKeyringWith(active *Key, keep time.Duration) (*Keyring, error) {
	next, err := NewKey()
	if err != nil {
		return nil, err
	}
	r := &Keyring{active: active, next: next, keep: keep, now: time.Now}
	r.publish()
	return r, nil
}

// minSecret is how long a shared secret is at least, in bytes. It must be
// random, like the output of "openssl rand -base64 32": a passphrase can be
// guessed offline from the public keys.
const minSecret = 32

// NewSharedKeyring makes a keyring that is the same in every process with the
// same secret: each period of length every has its own key, worked out from the
// secret and the period's number. So several issuers sign and check each
// other's tokens without talking to each other, and one that restarts goes on
// with the keys it had. Keys turn by the clock; Rotate doesn't apply.
//
// Clocks may be a few minutes apart: one that is behind finds the new key
// published as the next one, one that is ahead still has the old one.
func NewSharedKeyring(secret []byte, every, keep time.Duration) (*Keyring, error) {
	return newSharedKeyring(secret, every, keep, time.Now)
}

func newSharedKeyring(secret []byte, every, keep time.Duration, now func() time.Time) (*Keyring, error) {
	if len(secret) < minSecret {
		return nil, errors.New("agenttoken: a shared secret is at least " + strconv.Itoa(minSecret) + " bytes")
	}
	if every < time.Second || keep > every {
		return nil, errors.New("agenttoken: shared keys sign for at least a second, and for no less than they are kept")
	}
	r := &Keyring{keep: keep, now: now, secret: slices.Clone(secret), every: every}
	return r, r.turn()
}

// derive works out the key of one period.
func (r *Keyring) derive(period int64) (*Key, error) {
	seed, err := hkdf.Key(sha256.New, r.secret, nil, "katana agent token signing key "+strconv.FormatInt(period, 10), ed25519.SeedSize)
	if err != nil {
		return nil, err
	}
	return KeyFromSeed(seed)
}

// turn sets the keys the time calls for.
func (r *Keyring) turn() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	period := r.now().UnixNano() / int64(r.every)
	var keys [3]*Key
	for i := range keys {
		var err error
		if keys[i], err = r.derive(period - 1 + int64(i)); err != nil {
			return err
		}
	}
	began := time.Unix(0, period*int64(r.every))
	r.active, r.next, r.turns = keys[1], keys[2], began.Add(r.every)
	r.retired = []retiredKey{{keys[0], began.Add(r.keep)}}
	r.publish()
	return nil
}

// rlock takes the read lock, with the keys up to date.
func (r *Keyring) rlock() {
	r.mu.RLock()
	if r.secret == nil || r.now().Before(r.turns) {
		return
	}
	r.mu.RUnlock()
	r.turn() // can't fail: the same call worked in newSharedKeyring
	r.mu.RLock()
}

// Active is the key that signs new tokens.
func (r *Keyring) Active() *Key {
	r.rlock()
	defer r.mu.RUnlock()
	return r.active
}

// Rotate retires the active key and starts signing with the next one.
func (r *Keyring) Rotate() error {
	if r.secret != nil {
		return errors.New("agenttoken: shared keys turn by the clock")
	}
	fresh, err := NewKey()
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	r.retired = slices.DeleteFunc(r.retired, func(k retiredKey) bool { return !now.Before(k.until) })
	r.retired = append(r.retired, retiredKey{r.active, now.Add(r.keep)})
	r.active, r.next = r.next, fresh
	r.publish()
	return nil
}

// RotateEvery rotates on a timer until stop is closed.
func (r *Keyring) RotateEvery(every time.Duration, stop <-chan struct{}, onErr func(error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if err := r.Rotate(); err != nil && onErr != nil {
				onErr(err)
			}
		}
	}
}

// PublicKey finds a published key.
func (r *Keyring) PublicKey(kid string) (ed25519.PublicKey, bool) {
	r.rlock()
	defer r.mu.RUnlock()
	if r.active.ID == kid {
		return r.active.Public, true
	}
	if r.next.ID == kid {
		return r.next.Public, true
	}
	now := r.now()
	for _, k := range r.retired {
		if k.key.ID == kid && now.Before(k.until) {
			return k.key.Public, true
		}
	}
	return nil, false
}

// JWKS is the published key set as JSON (RFC 7517).
func (r *Keyring) JWKS() []byte {
	r.rlock()
	defer r.mu.RUnlock()
	return r.jwks
}

func (r *Keyring) publish() {
	keys := []*Key{r.active, r.next}
	for _, k := range r.retired {
		keys = append(keys, k.key)
	}
	r.jwks = MarshalJWKS(keys...)
}

type jwk struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
}

// MarshalJWKS writes public keys as a JWKS.
func MarshalJWKS(keys ...*Key) []byte {
	set := struct {
		Keys []jwk `json:"keys"`
	}{Keys: make([]jwk, len(keys))}
	for i, k := range keys {
		set.Keys[i] = jwk{Kty: "OKP", Crv: "Ed25519", X: b64.EncodeToString(k.Public), Kid: k.ID, Use: "sig", Alg: "EdDSA"}
	}
	out, _ := json.Marshal(set)
	return out
}

// KeySet is a fixed set of public keys by id.
type KeySet map[string]ed25519.PublicKey

func (s KeySet) PublicKey(kid string) (ed25519.PublicKey, bool) {
	k, ok := s[kid]
	return k, ok
}

// ParseJWKS reads the Ed25519 keys in a JWKS and skips any other kind. A key
// whose id doesn't match its thumbprint is an error.
func ParseJWKS(data []byte) (KeySet, error) {
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(data, &set); err != nil {
		return nil, err
	}
	out := KeySet{}
	for _, k := range set.Keys {
		if k.Kty != "OKP" || k.Crv != "Ed25519" || (k.Use != "" && k.Use != "sig") {
			continue
		}
		x, err := b64.DecodeString(k.X)
		if err != nil || len(x) != ed25519.PublicKeySize {
			return nil, errors.New("agenttoken: JWKS has a malformed Ed25519 key")
		}
		pub := ed25519.PublicKey(x)
		if k.Kid != thumbprint(pub) {
			return nil, errors.New("agenttoken: JWKS key id is not the key's thumbprint")
		}
		out[k.Kid] = pub
	}
	return out, nil
}
