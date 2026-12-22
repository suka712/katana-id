// Package agents lets signed-in users grant agents permission to act for them,
// and serves the agent token endpoints: token exchange, verify and JWKS.
package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	gendb "gitlab.com/nauri/katana-id/server/internal/db/generated"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
	"gitlab.com/nauri/katana-id/server/internal/workload"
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
	// Buses take each revocation to the other verifiers.
	Buses []Bus
	// Workloads checks the workloads that grants name. Nil: grants can't name any.
	Workloads *workload.Verifier
	// Revoked, if set, hears of each revocation made here. It must not block.
	Revoked func(agenttoken.Revocation)
}

// Bus carries revocations to other verifiers: a revbus.Publisher, or a
// revbus.Redis for the server's other replicas.
type Bus interface {
	// Publish sends one and waits until the bus has stored it.
	Publish(context.Context, agenttoken.Revocation) error
	// Send publishes one in the background, retrying until the bus has it.
	Send(agenttoken.Revocation) bool
}

// NewHandler serves grants and tokens. The verifier is the server's own, used
// by the HTTP verify endpoint; revocations made here take effect in it at once.
func NewHandler(pool *pgxpool.Pool, sessionEmail func(*http.Request) (string, bool), issuer *agenttoken.Issuer, verifier *agenttoken.Verifier) *Handler {
	return &Handler{pool: pool, queries: gendb.New(pool), sessionEmail: sessionEmail, issuer: issuer, verifier: verifier}
}

// GrantRoutes needs a signed-in session: an agent token can't make grants.
func (h *Handler) GrantRoutes(r chi.Router) {
	r.Get("/", h.signedIn(h.list))
	r.Post("/", h.signedIn(h.create))
	r.Delete("/{id}", h.signedIn(h.revoke))
}

// Exchange is the RFC 8693 token endpoint, backed by the stored grants.
func (h *Handler) Exchange(opts ...agenttoken.ExchangeOption) http.Handler {
	check := func(ctx context.Context, jwt string) (string, error) { return h.Workloads.Check(ctx, jwt) }
	return agenttoken.ExchangeHandler(h.issuer, h, append(opts, agenttoken.WithWorkloads(check))...)
}

// Verify is the HTTP verify endpoint.
func (h *Handler) Verify(opts ...agenttoken.HandlerOption) http.Handler {
	return agenttoken.VerifyHandler(h.verifier, "", opts...)
}

type grantBody struct {
	ID        string    `json:"id"`
	AgentID   string    `json:"agent_id"`
	Scopes    []string  `json:"scopes"`
	Audiences []string  `json:"audiences"`
	Workload  string    `json:"workload,omitempty"`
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
			p.Write(w, httputil.RequestID(r))
		}
	}
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, email string) *httputil.Problem {
	var body struct {
		AgentID   string   `json:"agent_id"`
		Scopes    []string `json:"scopes"`
		Audiences []string `json:"audiences"`
		Days      int      `json:"days"`
		Workload  string   `json:"workload"`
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

	if body.Workload != "" {
		if err := h.Workloads.Accepts(body.Workload); err != nil {
			return invalid("workload: " + err.Error() + ".")
		}
	}

	secret := agenttoken.NewGrantSecret()
	row, err := h.insert(r.Context(), email, gendb.CreateGrantParams{
		AgentID:    body.AgentID,
		Scopes:     scopes,
		Audiences:  audiences,
		Prefix:     secret[:shownChars],
		SecretHash: hash(secret),
		ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(time.Duration(days) * 24 * time.Hour), Valid: true},
		Workload:   body.Workload,
	})
	if errors.Is(err, errTooMany) {
		return httputil.NewProblem(http.StatusConflict, "grant_limit_reached", fmt.Sprintf("You can have %d active grants. Revoke one first.", maxActiveGrants))
	}
	if err != nil {
		return internal(r.Context(), err)
	}
	httputil.WriteJSON(w, http.StatusCreated, struct {
		grantBody
		Secret string `json:"secret"`
	}{
		grantBody: grantBody{ID: uuidString(row.ID), AgentID: row.AgentID, Scopes: row.Scopes, Audiences: row.Audiences, Workload: row.Workload, Prefix: row.Prefix, CreatedAt: row.CreatedAt.Time.UTC(), ExpiresAt: row.ExpiresAt.Time.UTC()},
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
		return internal(r.Context(), err)
	}
	grants := make([]grantBody, len(rows))
	for i, g := range rows {
		grants[i] = grantBody{ID: uuidString(g.ID), AgentID: g.AgentID, Scopes: g.Scopes, Audiences: g.Audiences, Workload: g.Workload, Prefix: g.Prefix, CreatedAt: g.CreatedAt.Time.UTC(), ExpiresAt: g.ExpiresAt.Time.UTC()}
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
	err = h.revokeNow(r.Context(), func(q *gendb.Queries) (pgtype.UUID, agenttoken.Revocation, error) {
		user, err := q.RevokeGrant(r.Context(), gendb.RevokeGrantParams{ID: pgtype.UUID{Bytes: id, Valid: true}, Email: email})
		return user, agenttoken.Revocation{Kind: agenttoken.RevokeGrant, Grant: id.String(), At: time.Now().Unix()}, err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return missing
	}
	if err != nil {
		return internal(r.Context(), err)
	}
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
		Workload:  row.Workload,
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

func internal(ctx context.Context, err error) *httputil.Problem {
	slog.ErrorContext(ctx, "agents", "err", err)
	return httputil.NewProblem(http.StatusInternalServerError, "internal", "Something went wrong.")
}
