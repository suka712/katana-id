// Package agents lets signed-in users grant agents permission to act for them,
// and serves the agent token endpoints: token exchange, verify and JWKS.
package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
	gendb "gitlab.com/nauri/katana-id/server/internal/db/generated"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

const (
	maxActiveGrants = 20
	maxScopes       = 20
	maxAudiences    = 10
	maxNameLen      = 64
	defaultDays     = 30
	maxDays         = 90
	shownChars      = 12 // of the secret, kept readable to tell grants apart
)

var errTooMany = errors.New("too many active grants")

type Handler struct {
	pool         *pgxpool.Pool
	queries      *gendb.Queries
	sessionEmail func(*http.Request) (string, bool)
	issuer       *agenttoken.Issuer
	verifier     *agenttoken.Verifier
	bus          Bus
	record       func(audit.Event)
}

// RecordTo reports to record every token issued or refused, every check by
// the server's own verify endpoint, and every revocation. record must not
// block. Call it before serving.
func (h *Handler) RecordTo(record func(audit.Event)) { h.record = record }

// SessionUser names the signed-in user as token subjects do.
func (h *Handler) SessionUser(r *http.Request) (string, bool, error) {
	email, ok := h.sessionEmail(r)
	if !ok {
		return "", false, nil
	}
	user, err := h.queries.GetUserByEmail(r.Context(), email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return userID(user.ID), true, nil
}

func (h *Handler) note(e audit.Event) {
	if h.record != nil {
		h.record(e)
	}
}

// Bus carries revocations to every verifier: a revbus.Publisher.
type Bus interface {
	// Publish sends one and waits until the bus has stored it.
	Publish(context.Context, agenttoken.Revocation) error
	// Send publishes one in the background, retrying until the bus has it.
	Send(agenttoken.Revocation) bool
}

// NewHandler serves grants and tokens. The verifier is the server's own, used
// by the HTTP verify endpoint; revocations take effect in it at once, and the
// bus takes them to every other verifier.
func NewHandler(pool *pgxpool.Pool, sessionEmail func(*http.Request) (string, bool), issuer *agenttoken.Issuer, verifier *agenttoken.Verifier, bus Bus) *Handler {
	return &Handler{pool: pool, queries: gendb.New(pool), sessionEmail: sessionEmail, issuer: issuer, verifier: verifier, bus: bus}
}

// GrantRoutes needs a signed-in session: an agent token can't make grants.
func (h *Handler) GrantRoutes(r chi.Router) {
	r.Get("/", h.signedIn(h.list))
	r.Post("/", h.signedIn(h.create))
	r.Delete("/{id}", h.signedIn(h.revoke))
}

// Exchange is the RFC 8693 token endpoint, backed by the stored grants.
func (h *Handler) Exchange() http.Handler {
	return agenttoken.ExchangeHandler(h.issuer, h, agenttoken.WithExchangeRecorder(func(o *agenttoken.ExchangeOutcome) {
		e := audit.Event{Kind: audit.KindIssue, Outcome: o.Code, User: o.Grant.UserID, Agent: o.Grant.AgentID,
			Audience: o.Audience, Action: strings.Join(o.Scopes, " "), Task: o.Task}
		if o.Claims != nil {
			e.TokenID = o.Claims.ID
		}
		h.note(e)
	}))
}

// Verify is the HTTP verify endpoint.
func (h *Handler) Verify() http.Handler {
	return agenttoken.VerifyHandler(h.verifier, "", agenttoken.WithRecorder(func(o *agenttoken.Outcome) {
		e := audit.Event{Kind: audit.KindVerify, Outcome: o.Code, Audience: o.Audience}
		if c := o.Claims; c != nil {
			e.User, e.Agent, e.Task, e.TokenID = c.Subject, c.Actor.Subject, c.TaskID, c.ID
		}
		h.note(e)
	}))
}

type grantBody struct {
	ID        string    `json:"id"`
	AgentID   string    `json:"agent_id"`
	Scopes    []string  `json:"scopes"`
	Audiences []string  `json:"audiences"`
	Prefix    string    `json:"prefix"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (h *Handler) signedIn(next func(http.ResponseWriter, *http.Request, string) *httputil.Problem) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var p *httputil.Problem
		if email, ok := h.sessionEmail(r); ok {
			p = next(w, r, email)
		} else {
			p = httputil.NewProblem(http.StatusUnauthorized, "unauthorized", "Sign in to manage agent grants.")
		}
		if p != nil {
			p.Write(w, httputil.NewRequestID())
		}
	}
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, email string) *httputil.Problem {
	var body struct {
		AgentID   string   `json:"agent_id"`
		Scopes    []string `json:"scopes"`
		Audiences []string `json:"audiences"`
		Days      int      `json:"days"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		return invalid("Request body is not valid JSON for this endpoint.")
	}
	if _, err := dec.Token(); err != io.EOF {
		return invalid("Request body is not valid JSON for this endpoint.")
	}
	if !validName(body.AgentID) {
		return invalid(fmt.Sprintf("agent_id is 1 to %d letters, digits, '-', '_', '.' or ':'.", maxNameLen))
	}
	scopes, ok := validList(body.Scopes, maxScopes)
	if !ok {
		return invalid(fmt.Sprintf("scopes is a list of 1 to %d names, each 1 to %d letters, digits, '-', '_', '.' or ':'.", maxScopes, maxNameLen))
	}
	audiences, ok := validList(body.Audiences, maxAudiences)
	if !ok {
		return invalid(fmt.Sprintf("audiences is a list of 1 to %d tool names, each 1 to %d letters, digits, '-', '_', '.' or ':'.", maxAudiences, maxNameLen))
	}
	days := body.Days
	if days == 0 {
		days = defaultDays
	}
	if days < 1 || days > maxDays {
		return invalid(fmt.Sprintf("days is 1 to %d.", maxDays))
	}

	secret := agenttoken.NewGrantSecret()
	row, err := h.insert(r.Context(), email, gendb.CreateGrantParams{
		AgentID:    body.AgentID,
		Scopes:     scopes,
		Audiences:  audiences,
		Prefix:     secret[:shownChars],
		SecretHash: hash(secret),
		ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(time.Duration(days) * 24 * time.Hour), Valid: true},
	})
	if errors.Is(err, errTooMany) {
		return httputil.NewProblem(http.StatusConflict, "grant_limit_reached", fmt.Sprintf("You can have %d active grants. Revoke one first.", maxActiveGrants))
	}
	if err != nil {
		return internal(err)
	}
	httputil.WriteJSON(w, http.StatusCreated, struct {
		grantBody
		Secret string `json:"secret"`
	}{
		grantBody: grantBody{ID: uuidString(row.ID), AgentID: row.AgentID, Scopes: row.Scopes, Audiences: row.Audiences, Prefix: row.Prefix, CreatedAt: row.CreatedAt.Time.UTC(), ExpiresAt: row.ExpiresAt.Time.UTC()},
		Secret:    secret,
	})
	return nil
}

// insert locks the user row, so parallel requests can't slip past the cap.
func (h *Handler) insert(ctx context.Context, email string, p gendb.CreateGrantParams) (row gendb.CreateGrantRow, err error) {
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		q := h.queries.WithTx(tx)
		user, err := q.LockUserByEmail(ctx, email)
		if err != nil {
			return err
		}
		active, err := q.CountActiveGrants(ctx, user)
		if err != nil {
			return err
		}
		if active >= maxActiveGrants {
			return errTooMany
		}
		p.UserID = user
		row, err = q.CreateGrant(ctx, p)
		return err
	})
	return row, err
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, email string) *httputil.Problem {
	rows, err := h.queries.ListGrants(r.Context(), email)
	if err != nil {
		return internal(err)
	}
	grants := make([]grantBody, len(rows))
	for i, g := range rows {
		grants[i] = grantBody{ID: uuidString(g.ID), AgentID: g.AgentID, Scopes: g.Scopes, Audiences: g.Audiences, Prefix: g.Prefix, CreatedAt: g.CreatedAt.Time.UTC(), ExpiresAt: g.ExpiresAt.Time.UTC()}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"grants": grants})
	return nil
}

// revoke stops new tokens from the grant and refuses the ones it already
// gave out, everywhere.
func (h *Handler) revoke(w http.ResponseWriter, r *http.Request, email string) *httputil.Problem {
	missing := httputil.NewProblem(http.StatusNotFound, "not_found", "You have no active grant with this id.")
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return missing
	}
	rev := agenttoken.Revocation{Kind: agenttoken.RevokeGrant, Grant: id.String(), At: time.Now().Unix()}
	var grant gendb.RevokeGrantRow
	err = pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.queries.WithTx(tx)
		var err error
		grant, err = q.RevokeGrant(r.Context(), gendb.RevokeGrantParams{ID: pgtype.UUID{Bytes: id, Valid: true}, Email: email})
		if err != nil {
			return err
		}
		rev, _, err = record(r.Context(), q, grant.UserID, rev)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return missing
	}
	if err != nil {
		return internal(err)
	}
	h.push(rev)
	h.note(audit.Event{Kind: audit.KindRevoke, Outcome: "ok", User: userID(grant.UserID), Agent: grant.AgentID, Action: agenttoken.RevokeGrant})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// LookupGrant makes the handler an agenttoken.GrantStore. Each exchange reads
// the database, so a revoked grant stops working at once.
func (h *Handler) LookupGrant(ctx context.Context, secret string) (agenttoken.Grant, error) {
	if !strings.HasPrefix(secret, agenttoken.GrantPrefix) {
		return agenttoken.Grant{}, agenttoken.ErrUnknownGrant
	}
	row, err := h.queries.GetLiveGrant(ctx, hash(secret))
	if errors.Is(err, pgx.ErrNoRows) {
		return agenttoken.Grant{}, agenttoken.ErrUnknownGrant
	}
	if err != nil {
		return agenttoken.Grant{}, err
	}
	return agenttoken.Grant{
		ID:        uuidString(row.ID),
		UserID:    userID(row.UserID),
		AgentID:   row.AgentID,
		Scopes:    row.Scopes,
		Audiences: row.Audiences,
		ExpiresAt: row.ExpiresAt.Time,
	}, nil
}

// userID is the sub claim: the user's id, never their email.
func userID(id pgtype.UUID) string { return uuidString(id) }

func uuidString(id pgtype.UUID) string { return uuid.UUID(id.Bytes).String() }

func hash(secret string) []byte {
	sum := agenttoken.HashGrantSecret(secret)
	return sum[:]
}

func validName(s string) bool {
	if s == "" || len(s) > maxNameLen {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.:", r)) {
			return false
		}
	}
	return true
}

// validList checks names and drops repeats, keeping the order.
func validList(in []string, limit int) ([]string, bool) {
	if len(in) == 0 || len(in) > limit {
		return nil, false
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !validName(s) {
			return nil, false
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, true
}

func invalid(detail string) *httputil.Problem {
	return httputil.NewProblem(http.StatusBadRequest, "invalid_request", detail)
}

func internal(err error) *httputil.Problem {
	log.Printf("agents: %v", err)
	return httputil.NewProblem(http.StatusInternalServerError, "internal", "Something went wrong.")
}
