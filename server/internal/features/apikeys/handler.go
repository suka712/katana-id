// Package apikeys lets signed-in users create, list and revoke API keys, and
// checks keys sent to the normalization API.
package apikeys

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	gendb "gitlab.com/nauri/katana-id/server/internal/db/generated"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
	"gitlab.com/nauri/katana-id/server/internal/limits"
)

const (
	keyPrefix    = "ktn_"
	shownChars   = 12 // how much of a key is kept readable, to tell keys apart
	maxActive    = 5
	maxNameRunes = 50
)

var errTooMany = errors.New("too many active keys")

type Handler struct {
	pool         *pgxpool.Pool
	queries      *gendb.Queries
	sessionEmail func(*http.Request) (string, bool)
	limits       *limits.Limiter
}

// createsPerDay keeps someone from filling the table by replacing their key over and over.
var createsPerDay = limits.Limit{Name: "key-creates", Max: 10, Window: 24 * time.Hour}

func NewHandler(pool *pgxpool.Pool, sessionEmail func(*http.Request) (string, bool), lim *limits.Limiter) *Handler {
	return &Handler{
		pool:         pool,
		queries:      gendb.New(pool),
		sessionEmail: sessionEmail,
		limits:       lim,
	}
}

// Routes needs a signed-in session. An API key can't manage keys, so a leaked
// key can't be used to make more.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/", h.signedIn(h.list))
	r.Post("/", h.signedIn(h.create))
	r.Delete("/{id}", h.signedIn(h.revoke))
}

type keyBody struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	DailyLimit int32      `json:"daily_limit"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

type createdBody struct {
	keyBody
	Key string `json:"key"`
}

func (h *Handler) signedIn(next func(http.ResponseWriter, *http.Request, string) *httputil.Problem) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var p *httputil.Problem
		if email, ok := h.sessionEmail(r); ok {
			p = next(w, r, email)
		} else {
			p = httputil.NewProblem(http.StatusUnauthorized, "unauthorized", "Sign in to manage API keys.")
		}
		if p != nil {
			p.Write(w, httputil.RequestID(r))
		}
	}
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, email string) *httputil.Problem {
	var body struct {
		Name string `json:"name"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	if err := dec.Decode(&body); err != nil {
		return invalid("Request body is not valid JSON for this endpoint.")
	}
	if _, err := dec.Token(); err != io.EOF {
		return invalid("Request body is not valid JSON for this endpoint.")
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes || strings.ContainsFunc(name, unicode.IsControl) {
		return invalid(fmt.Sprintf("name must be 1 to %d printable characters.", maxNameRunes))
	}
	if h.limits.Exceeded(w, r, 1, createsPerDay.For(email)) {
		return httputil.NewProblem(http.StatusTooManyRequests, "rate_limited", "Too many keys created today.")
	}

	key := keyPrefix + rand.Text() // 130 random bits
	row, err := h.insert(r.Context(), email, name, key)
	if errors.Is(err, errTooMany) {
		return httputil.NewProblem(http.StatusConflict, "key_limit_reached", fmt.Sprintf("You can have %d active keys. Revoke one first.", maxActive))
	}
	if err != nil {
		return internal(r.Context(), err)
	}
	httputil.WriteJSON(w, http.StatusCreated, createdBody{
		keyBody: keyBody{ID: row.ID.String(), Name: row.Name, Prefix: row.Prefix, DailyLimit: row.DailyLimit, CreatedAt: row.CreatedAt.Time.UTC()},
		Key:     key,
	})
	return nil
}

// insert locks the user row, so parallel requests can't slip past the key cap.
func (h *Handler) insert(ctx context.Context, email, name, key string) (row gendb.CreateAPIKeyRow, err error) {
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		q := h.queries.WithTx(tx)
		user, err := q.LockUserByEmail(ctx, email)
		if err != nil {
			return err
		}
		active, err := q.CountActiveAPIKeys(ctx, user)
		if err != nil {
			return err
		}
		if active >= maxActive {
			return errTooMany
		}
		row, err = q.CreateAPIKey(ctx, gendb.CreateAPIKeyParams{UserID: user, Name: name, Prefix: key[:shownChars], KeyHash: hash(key)})
		return err
	})
	return row, err
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, email string) *httputil.Problem {
	rows, err := h.queries.ListAPIKeys(r.Context(), email)
	if err != nil {
		return internal(r.Context(), err)
	}
	keys := make([]keyBody, len(rows))
	for i, k := range rows {
		keys[i] = keyBody{ID: k.ID.String(), Name: k.Name, Prefix: k.Prefix, DailyLimit: k.DailyLimit, CreatedAt: k.CreatedAt.Time.UTC()}
		if k.LastUsedAt.Valid {
			used := k.LastUsedAt.Time.UTC()
			keys[i].LastUsedAt = &used
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"keys": keys})
	return nil
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request, email string) *httputil.Problem {
	// The same answer for a missing key and someone else's, so ids can't be probed.
	missing := httputil.NewProblem(http.StatusNotFound, "not_found", "You have no active key with this id.")
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return missing
	}
	n, err := h.queries.RevokeAPIKey(r.Context(), gendb.RevokeAPIKeyParams{ID: pgtype.UUID{Bytes: id, Valid: true}, Email: email})
	if err != nil {
		return internal(r.Context(), err)
	}
	if n == 0 {
		return missing
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Lookup checks a key sent by a caller. Revoking takes effect on the next request.
func (h *Handler) Lookup(ctx context.Context, key string) (normalize.Key, error) {
	if !strings.HasPrefix(key, keyPrefix) {
		return normalize.Key{}, normalize.ErrUnknownKey
	}
	row, err := h.queries.GetActiveAPIKey(ctx, hash(key))
	if errors.Is(err, pgx.ErrNoRows) {
		return normalize.Key{}, normalize.ErrUnknownKey
	}
	if err != nil {
		return normalize.Key{}, err
	}
	if err := h.queries.TouchAPIKey(ctx, row.ID); err != nil {
		slog.WarnContext(ctx, "API key last used", "err", err) // not worth failing the request
	}
	return normalize.Key{ID: row.ID.String(), AccountID: row.UserID.String(), DailyLimit: int(row.DailyLimit)}, nil
}

// hash needs no salt or slow function: keys are random, so there is nothing to guess.
func hash(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

func invalid(detail string) *httputil.Problem {
	return httputil.NewProblem(http.StatusBadRequest, "invalid_request", detail)
}

func internal(ctx context.Context, err error) *httputil.Problem {
	slog.ErrorContext(ctx, "API keys", "err", err)
	return httputil.NewProblem(http.StatusInternalServerError, "internal", "Something went wrong.")
}
