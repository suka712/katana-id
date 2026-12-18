package agenttoken

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// DefaultTTL is how long a token lives.
const DefaultTTL = 5 * time.Minute

// Issuer signs agent tokens.
type Issuer struct {
	Name string // the iss claim, normally the issuer's base URL
	Keys *Keyring
	TTL  time.Duration    // DefaultTTL when zero
	Now  func() time.Time // time.Now when nil
}

// Request says what a token is for.
type Request struct {
	UserID   string
	AgentID  string
	Audience string
	Scopes   []string
	TaskID   string
	GrantID  string // optional: the grant this token comes from
}

// Issue signs a token for the request.
func (i *Issuer) Issue(req Request) (string, Claims, error) {
	if req.UserID == "" || req.AgentID == "" || req.Audience == "" || req.TaskID == "" || len(req.Scopes) == 0 {
		return "", Claims{}, errors.New("agenttoken: a token needs a user, an agent, an audience, a task and a scope")
	}
	now := time.Now
	if i.Now != nil {
		now = i.Now
	}
	ttl := i.TTL
	if ttl == 0 {
		ttl = DefaultTTL
	}
	iat := now().Unix()
	c := Claims{
		Issuer:    i.Name,
		Subject:   req.UserID,
		Audience:  req.Audience,
		ClientID:  req.AgentID,
		Scope:     strings.Join(req.Scopes, " "),
		TaskID:    req.TaskID,
		Actor:     Actor{Subject: req.AgentID},
		IssuedAt:  iat,
		ExpiresAt: iat + int64(ttl/time.Second),
		ID:        rand.Text(),
		GrantID:   req.GrantID,
	}
	tok, err := Sign(i.Keys.Active(), c)
	return tok, c, err
}

// Sign makes a token with any claims. Issue is the normal way in; Sign is for
// tests and benchmarks that need tokens no issuer would make.
func Sign(k *Key, c Claims) (string, error) {
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	input := k.header + "." + b64.EncodeToString(payload)
	return input + "." + b64.EncodeToString(ed25519.Sign(k.private, []byte(input))), nil
}
