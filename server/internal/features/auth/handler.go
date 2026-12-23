package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/resend/resend-go/v3"
	"gitlab.com/nauri/katana-id/server/internal/db/generated"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
	"gitlab.com/nauri/katana-id/server/internal/limits"
)

var emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)

type sendOTPRequest struct {
	Email string
}

type successResponse struct {
	Message string `json:"message"`
}

type meResponse struct {
	Email    string `json:"email"`
	Username string `json:"username"`
}

type Handler struct {
	Queries     *gendb.Queries
	EmailClient *resend.Client
	limits      *limits.Limiter
}

// Limits per email address, on top of the per-IP ones in main. They stop one
// inbox being flooded, and a six-digit code being guessed from many IPs.
var (
	sendLimit   = limits.Limit{Name: "otp-send", Max: 1, Window: time.Minute}
	verifyLimit = limits.Limit{Name: "otp-verify", Max: 5, Window: 5 * time.Minute}
)

func NewHandler(queries *gendb.Queries, email *resend.Client, lim *limits.Limiter) *Handler {
	return &Handler{Queries: queries, EmailClient: email, limits: lim}
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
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

	ctx := r.Context()
	session, err := h.Queries.GetSession(ctx, pgtype.UUID{
		Bytes: token,
		Valid: true,
	})
	if err != nil {
		httputil.WriteJSON(w, http.StatusUnauthorized, httputil.ErrorResponse{Error: "Unauthorized"})
		return
	}

	email := session.Email
	user, err := h.Queries.GetUserByEmail(ctx, email)
	if err != nil {
		httputil.WriteJSON(w, http.StatusUnauthorized, httputil.ErrorResponse{Error: "Unauthorized"})
		return
	}

	httputil.WriteJSON(w, http.StatusOK, meResponse{
		Email:    email,
		Username: user.Username,
	})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("session"); err == nil {
		if id, err := uuid.Parse(cookie.Value); err == nil {
			h.Queries.DeleteSessionByToken(r.Context(), pgtype.UUID{Bytes: id, Valid: true})
		}
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})

	httputil.WriteJSON(w, http.StatusOK, successResponse{
		Message: "Logged out",
	})
}

func (h *Handler) SendOTP(w http.ResponseWriter, r *http.Request) {
	var req sendOTPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteJSON(w, http.StatusBadRequest, httputil.ErrorResponse{Error: "Invalid request"})
		return
	}

	if !emailRegex.MatchString(req.Email) {
		httputil.WriteJSON(w, http.StatusBadRequest, httputil.ErrorResponse{Error: "Invalid email"})
		return
	}

	if h.limits.Exceeded(w, r, 1, sendLimit.For(strings.ToLower(req.Email))) {
		httputil.WriteJSON(w, http.StatusTooManyRequests, httputil.ErrorResponse{Error: "Too many attempts. Please wait and try again."})
		return
	}

	otp, err := genOTP()
	if err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, httputil.ErrorResponse{Error: "Something went wrong"})
		return
	}

	expires := pgtype.Timestamptz{
		Time:  time.Now().Add(5 * time.Minute),
		Valid: true,
	}

	if err := h.Queries.CreateOTP(context.Background(), gendb.CreateOTPParams{
		Email:     req.Email,
		Otp:       otp,
		ExpiresAt: expires,
	}); err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, httputil.ErrorResponse{Error: "Something went wrong"})
		return
	}

	if err := sendOTP(h.EmailClient, req.Email, otp); err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, httputil.ErrorResponse{Error: "Something went wrong"})
		return
	}

	httputil.WriteJSON(w, http.StatusOK, successResponse{Message: "OTP sent"})
}

type verifyOTPRequest struct {
	Email string
	OTP   string
}

func (h *Handler) VerifyOTP(w http.ResponseWriter, r *http.Request) {
	var req verifyOTPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteJSON(w, http.StatusBadRequest, httputil.ErrorResponse{Error: "Invalid request"})
		return
	}

	if !emailRegex.MatchString(req.Email) {
		httputil.WriteJSON(w, http.StatusBadRequest, httputil.ErrorResponse{Error: "Invalid email"})
		return
	}

	if h.limits.Exceeded(w, r, 1, verifyLimit.For(strings.ToLower(req.Email))) {
		httputil.WriteJSON(w, http.StatusTooManyRequests, httputil.ErrorResponse{Error: "Too many attempts. Please wait and try again."})
		return
	}

	ctx := context.Background()

	otpRow, err := h.Queries.GetOTPByEmail(ctx, req.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.WriteJSON(w, http.StatusUnauthorized, httputil.ErrorResponse{Error: "Invalid or expired OTP"})
		return
	}
	if err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, httputil.ErrorResponse{Error: "Something went wrong"})
		return
	}

	if otpRow.Otp != req.OTP {
		httputil.WriteJSON(w, http.StatusUnauthorized, httputil.ErrorResponse{Error: "Invalid or expired OTP"})
		return
	}

	if err := h.Queries.DeleteOTPsByEmail(ctx, req.Email); err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, httputil.ErrorResponse{Error: "Something went wrong"})
		return
	}

	_, err = h.Queries.GetUserByEmail(ctx, req.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		username := strings.Split(req.Email, "@")[0]
		_, err = h.Queries.CreateUser(ctx, gendb.CreateUserParams{
			Username: username,
			Email:    req.Email,
		})
		if err != nil {
			httputil.WriteJSON(w, http.StatusInternalServerError, httputil.ErrorResponse{Error: "Something went wrong"})
			return
		}
	} else if err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, httputil.ErrorResponse{Error: "Something went wrong"})
		return
	}

	session, err := h.Queries.CreateSession(ctx, gendb.CreateSessionParams{
		Email:     req.Email,
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(7 * 24 * time.Hour), Valid: true},
	})
	if err != nil {
		httputil.WriteJSON(w, http.StatusInternalServerError, httputil.ErrorResponse{Error: "Something went wrong"})
		return
	}

	token := session.Token.String()

	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    token,
		Path:     "/",
		MaxAge:   7 * 24 * 60 * 60,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})

	httputil.WriteJSON(w, http.StatusOK, successResponse{Message: "OTP verified"})
}
