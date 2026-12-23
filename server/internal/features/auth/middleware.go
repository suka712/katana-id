package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

type contextKey string

const EmailKey contextKey = "email"

func (h *Handler) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil {
			httputil.WriteJSON(w, http.StatusUnauthorized, httputil.ErrorResponse{Error: "Unauthorized"})
			return
		}

		token, err := uuid.Parse(cookie.Value)
		if err != nil {
			httputil.WriteJSON(w, http.StatusUnauthorized, httputil.ErrorResponse{Error: "Unauthorized"})
			return
		}

		session, err := h.Queries.GetSession(r.Context(), pgtype.UUID{Bytes: token, Valid: true})
		if err != nil {
			httputil.WriteJSON(w, http.StatusUnauthorized, httputil.ErrorResponse{Error: "Unauthorized"})
			return
		}

		ctx := context.WithValue(r.Context(), EmailKey, session.Email)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// SessionEmail returns the signed-in user's email. Unlike RequireAuth it lets
// anonymous requests through, for routes that serve both.
func (h *Handler) SessionEmail(r *http.Request) (string, bool) {
	cookie, err := r.Cookie("session")
	if err != nil {
		return "", false
	}
	token, err := uuid.Parse(cookie.Value)
	if err != nil {
		return "", false
	}
	session, err := h.Queries.GetSession(r.Context(), pgtype.UUID{Bytes: token, Valid: true})
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			slog.ErrorContext(r.Context(), "session lookup", "err", err)
		}
		return "", false
	}
	return session.Email, true
}
