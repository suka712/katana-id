// Package agent is the agent's side of Katana: it holds a grant, trades it
// for a 5-minute token per task (RFC 8693 token exchange), and presents the
// token on every MCP request.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// Agent acts for one user with one grant.
type Agent struct {
	ID       string   // the agent id the grant names
	Grant    string   // the grant secret, ktg_...
	TokenURL string   // Katana's token endpoint, e.g. https://api.katanaid.com/v1/token
	Audience string   // the tool the tokens are for
	Scopes   []string // asked for each task; the grant must cover them
	HTTP     *http.Client

	mu    sync.Mutex
	task  string
	token string
	until time.Time
}

// ErrRefused is wrapped by Token when Katana won't issue a token.
var ErrRefused = errors.New("katana refused a token")

// Task starts a new task: the next request gets a fresh token for it.
func (a *Agent) Task(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.task, a.token = id, ""
}

// Token returns a token for the current task, trading the grant for one if
// there's none or it ends within 30 seconds.
func (a *Agent) Token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && time.Until(a.until) > 30*time.Second {
		return a.token, nil
	}
	form := url.Values{
		"grant_type":         {agenttoken.GrantTypeTokenExchange},
		"subject_token":      {a.Grant},
		"subject_token_type": {agenttoken.TokenTypeGrant},
		"actor_token":        {a.ID},
		"actor_token_type":   {agenttoken.TokenTypeAgentID},
		"audience":           {a.Audience},
		"scope":              {strings.Join(a.Scopes, " ")},
	}
	if a.task != "" {
		form.Set("task_id", a.task)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, a.TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := a.client().Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var body struct {
		Token     string `json:"access_token"`
		ExpiresIn int64  `json:"expires_in"`
		Error     string `json:"error"`
		Desc      string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&body); err != nil {
		return "", fmt.Errorf("token endpoint: %s: %w", res.Status, err)
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: %s (%s)", ErrRefused, body.Desc, body.Error)
	}
	a.token, a.until = body.Token, time.Now().Add(time.Duration(body.ExpiresIn)*time.Second)
	return a.token, nil
}

func (a *Agent) client() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return http.DefaultClient
}

// Connect opens an MCP session with the tool at endpoint, every request
// carrying the current task's token.
func (a *Agent) Connect(ctx context.Context, endpoint string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: a.ID, Version: "1.0.0"}, nil)
	t := &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: &bearer{a: a, next: a.client().Transport}}}
	return c.Connect(ctx, t, nil)
}

// bearer adds the token to each request. On a 401 it gets a new token and
// tries once more: a token may have just expired. A revoked grant gets no
// new token, so the 401 stands.
type bearer struct {
	a    *Agent
	next http.RoundTripper
}

func (b *bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	next := b.next
	if next == nil {
		next = http.DefaultTransport
	}
	send := func() (*http.Response, error) {
		tok, err := b.a.Token(r.Context())
		if err != nil {
			return nil, err
		}
		r2 := r.Clone(r.Context())
		if r.GetBody != nil {
			if r2.Body, err = r.GetBody(); err != nil {
				return nil, err
			}
		}
		r2.Header.Set("Authorization", "Bearer "+tok)
		return next.RoundTrip(r2)
	}
	res, err := send()
	if err != nil || res.StatusCode != http.StatusUnauthorized || r.GetBody == nil && r.Body != nil {
		return res, err
	}
	res.Body.Close()
	b.a.mu.Lock()
	b.a.token = "" // a new one for the retry
	b.a.mu.Unlock()
	return send()
}
