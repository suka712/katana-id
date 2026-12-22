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
	// Workload, if set, is the one workload that may use the grant, such as a
	// SPIFFE ID. It has to prove itself with each exchange; the secret alone is
	// worth nothing. See WithWorkloads.
	Workload string
}

// ErrWorkloadUnknowable means that a workload can't be checked right now, which
// says nothing about the token it sent.
var ErrWorkloadUnknowable = errors.New("agenttoken: can't check workloads now")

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
//	  or, for a grant with a Workload:
//	actor_token=<its JWT>         actor_token_type=urn:ietf:params:oauth:token-type:jwt
//	audience=<tool>  scope=<space-separated>  task_id=<optional, made up if absent>
//
// and answers with a 5-minute token for that one task. Without a Workload the
// agent id is only matched against the grant: the secret is the one credential,
// so whoever holds it can act as that agent.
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
		case f.Get("actor_token_type") != TokenTypeAgentID && f.Get("actor_token_type") != TokenTypeJWT || f.Get("actor_token") == "":
			refuse(http.StatusBadRequest, "invalid_request", "actor_token must be the agent id, with actor_token_type "+TokenTypeAgentID+", or the workload's JWT, with "+TokenTypeJWT)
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
		if status, code, desc := checkActor(r.Context(), &grant, f.Get("actor_token"), f.Get("actor_token_type"), o.workload); status != 0 {
			refuse(status, code, desc)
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

// checkActor decides whether whoever sent this actor token may use the grant.
// The status is 0 if so.
func checkActor(ctx context.Context, grant *Grant, token, typ string, workload func(context.Context, string) (string, error)) (status int, code, desc string) {
	switch {
	case grant.Workload == "" && typ != TokenTypeAgentID:
		return http.StatusBadRequest, "invalid_grant", "the grant names no workload: send the agent id, with actor_token_type " + TokenTypeAgentID
	case grant.Workload == "" && token != grant.AgentID:
		return http.StatusBadRequest, "invalid_grant", "the grant is not for this agent"
	case grant.Workload == "":
		return 0, "", ""
	case typ != TokenTypeJWT:
		return http.StatusBadRequest, "invalid_grant", "the grant is for one workload: send its JWT, with actor_token_type " + TokenTypeJWT
	}
	id, err := "", ErrWorkloadUnknowable
	if workload != nil {
		id, err = workload(ctx, token)
	}
	switch {
	case errors.Is(err, ErrWorkloadUnknowable):
		slog.ErrorContext(ctx, "token exchange: workload", "err", err)
		return http.StatusServiceUnavailable, "temporarily_unavailable", "the workload can't be checked right now"
	case err != nil:
		slog.InfoContext(ctx, "token exchange: workload refused", "err", err)
		return http.StatusBadRequest, "invalid_grant", "the actor_token is not a good JWT from a trusted workload, meant for this server"
	case id != grant.Workload:
		return http.StatusBadRequest, "invalid_grant", "the grant is not for this workload"
	}
	return 0, "", ""
}

// An ExchangeOption changes what ExchangeHandler does.
type ExchangeOption func(*exchangeOptions)

type exchangeOptions struct {
	record   func(*ExchangeOutcome)
	workload func(context.Context, string) (string, error)
}

// WithWorkloads makes grants with a Workload usable. check takes the JWT an
// agent sent to prove which workload it is, and returns that workload's name if
// the JWT is good, from someone trusted, and meant for this server. Its error
// is ErrWorkloadUnknowable if it can't tell.
func WithWorkloads(check func(ctx context.Context, jwt string) (string, error)) ExchangeOption {
	return func(o *exchangeOptions) { o.workload = check }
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
