package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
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
		user, err := h.queries.GetUserByEmail(r.Context(), email)
		if err != nil {
			return internal(err)
		}
		rev := agenttoken.Revocation{Kind: agenttoken.RevokeUser, User: userID(user.ID), At: time.Now().Unix()}
		if body.AgentID != "" {
			rev.Kind, rev.Agent = agenttoken.RevokeAgent, body.AgentID
		}
		rev, _, err = record(r.Context(), h.queries, user.ID, rev)
		if err != nil {
			return internal(err)
		}
		h.push(rev)
		h.note(audit.Event{Kind: audit.KindRevoke, Outcome: "ok", User: rev.User, Agent: rev.Agent, Action: rev.Kind})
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
	rev := agenttoken.Revocation{Kind: agenttoken.RevokeToken, JTI: c.ID, At: c.ExpiresAt}
	rev, fresh, err := record(r.Context(), h.queries, pgtype.UUID{Bytes: user, Valid: true}, rev)
	if err != nil {
		log.Printf("agents: revoke token: %v", err)
		w.Header().Set("Retry-After", "1")
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "the token was not revoked; try again")
		return
	}
	if fresh {
		h.push(rev)
		h.note(audit.Event{Kind: audit.KindRevoke, Outcome: "ok", User: c.Subject, Agent: c.Actor.Subject,
			Audience: c.Audience, Action: agenttoken.RevokeToken, Task: c.TaskID, TokenID: c.ID})
	}
}

// Resync applies and publishes again every revocation of the last window,
// after a restart: the bus may have lost them, and verifiers drop repeats.
// It waits until the bus has stored them, so a verifier that joins once the
// server is up can't find the stream still missing some. If the bus is down,
// the rest go out in the background as soon as it is back.
func (h *Handler) Resync(ctx context.Context, window time.Duration) (int, error) {
	rows, err := h.queries.RecentRevocations(ctx, pgtype.Timestamptz{Time: time.Now().Add(-window), Valid: true})
	if err != nil {
		return 0, err
	}
	busDown := false
	for _, row := range rows {
		r := fromRow(row)
		if err := h.verifier.Apply(r); err != nil {
			log.Printf("agents: apply revocation %s: %v", r.ID, err)
			continue
		}
		if !busDown {
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := h.bus.Publish(pctx, r)
			cancel()
			if err == nil {
				continue
			}
			log.Printf("agents: resync: the bus is down (%v); the rest go out in the background", err)
			busDown = true
		}
		h.bus.Send(r)
	}
	return len(rows), nil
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

// push makes the revocation take effect here at once, then sends it to every
// other verifier.
func (h *Handler) push(r agenttoken.Revocation) {
	if err := h.verifier.Apply(r); err != nil {
		log.Printf("agents: apply revocation %s: %v", r.ID, err)
		return
	}
	h.bus.Send(r)
}

func fromRow(row gendb.RecentRevocationsRow) agenttoken.Revocation {
	r := agenttoken.Revocation{ID: uuidString(row.ID), Kind: row.Kind, At: row.Cutoff.Time.Unix()}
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
