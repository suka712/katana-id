package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	gendb "gitlab.com/nauri/katana-id/server/internal/db/generated"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

// RevokeAll refuses the signed-in user's agent tokens, everywhere: all of
// them, or with {"agent_id":"..."} one agent's.
func (h *Handler) RevokeAll(w http.ResponseWriter, r *http.Request) {
	h.signedIn(func(w http.ResponseWriter, r *http.Request, email string) *httputil.Problem {
		var body struct {
			AgentID string `json:"agent_id"`
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<10))
		if err != nil {
			return invalid("Request body is too large.")
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if dec.Decode(&body) != nil || !validName(body.AgentID) {
				return invalid(fmt.Sprintf(`Send no body to revoke every agent token, or {"agent_id":"..."} for one agent's: 1 to %d letters, digits, '-', '_', '.' or ':'.`, maxNameLen))
			}
		}
		err = h.revokeNow(r.Context(), func(q *gendb.Queries) (pgtype.UUID, agenttoken.Revocation, error) {
			user, err := q.GetUserByEmail(r.Context(), email)
			rev := agenttoken.Revocation{Kind: agenttoken.RevokeUser, User: userID(user.ID), At: time.Now().Unix()}
			if body.AgentID != "" {
				rev.Kind, rev.Agent = agenttoken.RevokeAgent, body.AgentID
			}
			return user.ID, rev, err
		})
		if err != nil {
			return internal(r.Context(), err)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})(w, r)
}

// RevokeToken is the token revocation endpoint of RFC 7009: whoever holds a
// token may revoke it, such as an agent whose task is done. As the RFC asks,
// an invalid or expired token gets the same 200 as a good one.
func (h *Handler) RevokeToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil || r.PostForm.Get("token") == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "send the token as a form field: token=<the token>")
		return
	}
	c, err := h.verifier.Authentic(r.PostForm.Get("token"))
	if err != nil {
		return // nothing that could be used, so nothing to revoke
	}
	user, err := uuid.Parse(c.Subject)
	if err != nil {
		return
	}
	err = h.revokeNow(r.Context(), func(*gendb.Queries) (pgtype.UUID, agenttoken.Revocation, error) {
		return pgtype.UUID{Bytes: user, Valid: true}, agenttoken.Revocation{Kind: agenttoken.RevokeToken, JTI: c.ID, At: c.ExpiresAt}, nil
	})
	if err != nil {
		slog.ErrorContext(r.Context(), "agents: revoke token", "err", err)
		w.Header().Set("Retry-After", "1")
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "the token was not revoked; try again")
	}
}

// Recent is the revocations recorded since a time, oldest first.
func (h *Handler) Recent(ctx context.Context, since time.Time) ([]agenttoken.Revocation, error) {
	rows, err := h.queries.RecentRevocations(ctx, pgtype.Timestamptz{Time: since, Valid: true})
	if err != nil {
		return nil, err
	}
	out := make([]agenttoken.Revocation, len(rows))
	for i, row := range rows {
		out[i] = fromRow(row)
	}
	return out, nil
}

// Resync applies every revocation of the last window and publishes it on bus
// again, after a restart: the bus may have lost them, and verifiers drop
// repeats. It waits until the bus has stored them, so a verifier that joins
// once the server is up can't find the stream still missing some. If the bus
// is down, the rest go out in the background as soon as it is back.
func (h *Handler) Resync(ctx context.Context, bus Bus, window time.Duration) (int, error) {
	recent, err := h.Recent(ctx, time.Now().Add(-window))
	if err != nil {
		return 0, err
	}
	busDown := false
	for _, r := range recent {
		if err := h.verifier.Apply(r); err != nil {
			slog.Error("agents: apply revocation", "id", r.ID, "err", err)
			continue
		}
		if !busDown {
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := bus.Publish(pctx, r)
			cancel()
			if err == nil {
				continue
			}
			slog.Warn("agents: resync: the bus is down; the rest go out in the background", "err", err)
			busDown = true
		}
		bus.Send(r)
	}
	return len(recent), nil
}

// publishTimeout is how long a revocation waits for a bus that doesn't
// answer before it goes on without it.
const publishTimeout = 250 * time.Millisecond

// revokeNow records the revocation that what returns, for the user it
// returns, and makes it take effect: here at once, and on every other
// verifier through the buses. A nil return means it is recorded, and on each
// bus that could be reached; the others get it as soon as they are back.
//
// The buses have it before the database commits it. A crash in between leaves
// a revocation that took effect without a record, which the caller, having
// got no answer, makes again. The other way round, it would leave one on
// record that other verifiers hadn't heard of.
func (h *Handler) revokeNow(ctx context.Context, what func(*gendb.Queries) (pgtype.UUID, agenttoken.Revocation, error)) error {
	var rev agenttoken.Revocation
	var fresh bool
	var late []Bus
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		q := h.queries.WithTx(tx)
		user, r, err := what(q)
		if err != nil {
			return err
		}
		if rev, fresh, err = record(ctx, q, user, r); err != nil || !fresh {
			return err
		}
		for _, bus := range h.Buses {
			pctx, cancel := context.WithTimeout(ctx, publishTimeout)
			err := bus.Publish(pctx, rev)
			cancel()
			if err != nil {
				slog.WarnContext(ctx, "agents: a bus is down; the revocation goes out in the background", "id", rev.ID, "err", err)
				late = append(late, bus)
			}
		}
		return nil
	})
	if err != nil || !fresh {
		return err
	}
	if err := h.verifier.Apply(rev); err != nil {
		return err
	}
	if h.Revoked != nil {
		h.Revoked(rev)
	}
	for _, bus := range late {
		bus.Send(rev)
	}
	return nil
}

// record writes the durable record and gives r its id. fresh is false when
// the token was already revoked, and then nothing was written.
func record(ctx context.Context, q *gendb.Queries, user pgtype.UUID, r agenttoken.Revocation) (_ agenttoken.Revocation, fresh bool, _ error) {
	target := map[string]string{
		agenttoken.RevokeToken: r.JTI,
		agenttoken.RevokeGrant: r.Grant,
		agenttoken.RevokeAgent: r.Agent,
		agenttoken.RevokeUser:  r.User,
	}[r.Kind]
	r.Made = time.Now().UnixMilli()
	id, err := q.CreateRevocation(ctx, gendb.CreateRevocationParams{
		UserID: user,
		Kind:   r.Kind,
		Target: target,
		Cutoff: pgtype.Timestamptz{Time: time.Unix(r.At, 0), Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	r.ID = uuidString(id)
	return r, true, nil
}

func fromRow(row gendb.AgentRevocation) agenttoken.Revocation {
	r := agenttoken.Revocation{ID: uuidString(row.ID), Kind: row.Kind, At: row.Cutoff.Time.Unix(), Made: row.CreatedAt.Time.UnixMilli()}
	switch row.Kind {
	case agenttoken.RevokeToken:
		r.JTI = row.Target
	case agenttoken.RevokeGrant:
		r.Grant = row.Target
	case agenttoken.RevokeAgent:
		r.User, r.Agent = userID(row.UserID), row.Target
	case agenttoken.RevokeUser:
		r.User = userID(row.UserID)
	}
	return r
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(map[string]string{"error": code, "error_description": desc})
}
