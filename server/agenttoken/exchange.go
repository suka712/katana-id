package agenttoken

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Token exchange (RFC 8693) parameters. The subject token is a user's grant;
// the actor token is the agent's id.
const (
	GrantTypeTokenExchange = "urn:ietf:params:oauth:grant-type:token-exchange"
	TokenTypeGrant         = "urn:katana:token-type:grant"
	TokenTypeAgentID       = "urn:katana:token-type:agent-id"
	TokenTypeAccessToken   = "urn:ietf:params:oauth:token-type:access_token"
	TokenTypeJWT           = "urn:ietf:params:oauth:token-type:jwt"

	// GrantPrefix starts every grant secret, so a leaked one is easy to spot.
	GrantPrefix = "ktg_"
)

// A Grant is a user's standing permission for one agent: the scopes and tools
// it may ask tokens for. Each token gets a subset.
type Grant struct {
	ID        string
	UserID    string
	AgentID   string
	Scopes    []string
	Audiences []string
	ExpiresAt time.Time
}

// ErrUnknownGrant means no live grant has this secret.
var ErrUnknownGrant = errors.New("agenttoken: unknown, expired or revoked grant")

// GrantStore finds a grant by the secret its holder sends.
type GrantStore interface {
	LookupGrant(ctx context.Context, secret string) (Grant, error)
}

// NewGrantSecret makes a grant secret: the prefix and 130 random bits.
func NewGrantSecret() string { return GrantPrefix + rand.Text() }

// HashGrantSecret is how stores keep secrets: random secrets need no salt.
func HashGrantSecret(secret string) [32]byte { return sha256.Sum256([]byte(secret)) }

// MemoryGrants is a GrantStore in memory, for tests, benchmarks and the
// standalone tools.
type MemoryGrants struct {
	mu sync.RWMutex
	m  map[[32]byte]Grant
}

func (g *MemoryGrants) Add(secret string, grant Grant) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.m == nil {
		g.m = map[[32]byte]Grant{}
	}
	g.m[HashGrantSecret(secret)] = grant
}

func (g *MemoryGrants) LookupGrant(_ context.Context, secret string) (Grant, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	grant, ok := g.m[HashGrantSecret(secret)]
	if !ok || !time.Now().Before(grant.ExpiresAt) {
		return Grant{}, ErrUnknownGrant
	}
	return grant, nil
}

const maxTaskIDLen = 64

// ExchangeHandler is the token endpoint. It takes a form-encoded RFC 8693
// request:
//
//	grant_type=urn:ietf:params:oauth:grant-type:token-exchange
//	subject_token=<grant secret>  subject_token_type=urn:katana:token-type:grant
//	actor_token=<agent id>        actor_token_type=urn:katana:token-type:agent-id
//	audience=<tool>  scope=<space-separated>  task_id=<optional, made up if absent>
//
// and answers with a 5-minute token for that one task. The agent id is
// matched against the grant: in this version the grant secret is the only
// credential, so whoever holds it can act as that agent.
//
// With WithExchangeRecorder, every answer is reported, issued or refused.
func ExchangeHandler(iss *Issuer, grants GrantStore, opts ...ExchangeOption) http.Handler {
	var o exchangeOptions
	for _, opt := range opts {
		opt(&o)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := ExchangeOutcome{Request: r}
		answered := func(code string) {
			if o.record != nil {
				out.Code = code
				o.record(&out)
			}
		}
		refuse := func(status int, code, desc string) {
			oauthError(w, status, code, desc)
			answered(code)
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			refuse(http.StatusMethodNotAllowed, "invalid_request", "use POST")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
		if err := r.ParseForm(); err != nil {
			refuse(http.StatusBadRequest, "invalid_request", "send the parameters as application/x-www-form-urlencoded")
			return
		}
		f := r.PostForm
		switch {
		case f.Get("grant_type") != GrantTypeTokenExchange:
			refuse(http.StatusBadRequest, "unsupported_grant_type", "grant_type must be "+GrantTypeTokenExchange)
			return
		case f.Get("subject_token_type") != TokenTypeGrant || f.Get("subject_token") == "":
			refuse(http.StatusBadRequest, "invalid_request", "subject_token must be a grant, with subject_token_type "+TokenTypeGrant)
			return
		case f.Get("actor_token_type") != TokenTypeAgentID || f.Get("actor_token") == "":
			refuse(http.StatusBadRequest, "invalid_request", "actor_token must be the agent id, with actor_token_type "+TokenTypeAgentID)
			return
		case len(f["audience"]) != 1 || f.Get("audience") == "":
			refuse(http.StatusBadRequest, "invalid_target", "send exactly one audience: the tool the token is for")
			return
		}
		if t := f.Get("requested_token_type"); t != "" && t != TokenTypeAccessToken && t != TokenTypeJWT {
			refuse(http.StatusBadRequest, "invalid_request", "this issuer only issues access tokens")
			return
		}
		scopes := strings.Fields(f.Get("scope"))
		if len(scopes) == 0 {
			refuse(http.StatusBadRequest, "invalid_scope", "ask for at least one scope")
			return
		}
		task := f.Get("task_id")
		if task == "" {
			task = "task_" + rand.Text()
		} else if !validTaskID(task) {
			refuse(http.StatusBadRequest, "invalid_request", "task_id is up to 64 letters, digits, '-', '_', '.' or ':'")
			return
		}

		grant, err := grants.LookupGrant(r.Context(), f.Get("subject_token"))
		if errors.Is(err, ErrUnknownGrant) {
			refuse(http.StatusBadRequest, "invalid_grant", "the grant is unknown, expired or revoked")
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "token exchange: grant lookup", "err", err)
			refuse(http.StatusInternalServerError, "server_error", "try again")
			return
		}
		out.Grant, out.Audience, out.Scopes, out.Task = &grant, f.Get("audience"), scopes, task
		if grant.AgentID != f.Get("actor_token") {
			refuse(http.StatusBadRequest, "invalid_grant", "the grant is not for this agent")
			return
		}
		aud := f.Get("audience")
		if !slices.Contains(grant.Audiences, aud) {
			refuse(http.StatusBadRequest, "invalid_target", "the grant doesn't cover this audience")
			return
		}
		for _, s := range scopes {
			if !slices.Contains(grant.Scopes, s) {
				refuse(http.StatusBadRequest, "invalid_scope", "the grant doesn't cover scope "+s)
				return
			}
		}

		tok, c, err := iss.Issue(Request{UserID: grant.UserID, AgentID: grant.AgentID, Audience: aud, Scopes: scopes, TaskID: task, GrantID: grant.ID})
		if err != nil {
			slog.ErrorContext(r.Context(), "token exchange: issue", "err", err)
			refuse(http.StatusInternalServerError, "server_error", "try again")
			return
		}
		out.Claims = &c
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token":      tok,
			"issued_token_type": TokenTypeAccessToken,
			"token_type":        "Bearer",
			"expires_in":        c.ExpiresAt - c.IssuedAt,
			"scope":             c.Scope,
			"task_id":           c.TaskID,
		})
		answered("ok")
	})
}

// An ExchangeOption changes what ExchangeHandler does.
type ExchangeOption func(*exchangeOptions)

type exchangeOptions struct {
	record func(*ExchangeOutcome)
}

// ExchangeOutcome is how ExchangeHandler answered one request.
type ExchangeOutcome struct {
	Request *http.Request
	// Grant is nil when no live grant was found. Then the fields below it are
	// empty too: nothing the caller sent has been checked.
	Grant    *Grant
	Claims   *Claims // the issued token's; nil when refused
	Audience string
	Scopes   []string // asked for
	Task     string
	// Code is "ok", or the OAuth error the client got, such as
	// "invalid_grant" or "invalid_scope".
	Code string
}

// WithExchangeRecorder calls record after every answer. It runs on the
// request path, so it must not block.
func WithExchangeRecorder(record func(*ExchangeOutcome)) ExchangeOption {
	return func(o *exchangeOptions) { o.record = record }
}

func validTaskID(s string) bool {
	if len(s) > maxTaskIDLen {
		return false
	}
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.:", r)
		if !ok {
			return false
		}
	}
	return true
}

// oauthError answers in the RFC 6749 section 5.2 shape.
func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": desc})
}
