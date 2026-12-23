package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gitlab.com/nauri/katana-id/server/internal/limits"
)

// Both handlers must stop at the limit before touching the database or sending mail.
// Queries and EmailClient are nil here, so getting past it would panic.
func TestEmailLimits(t *testing.T) {
	lim := limits.New(nil)
	h := NewHandler(nil, nil, lim)
	lim.Take(context.Background(), 5, verifyLimit.For("a@example.com"))
	lim.Take(context.Background(), 1, sendLimit.For("a@example.com"))

	for name, handler := range map[string]http.HandlerFunc{"send": h.SendOTP, "verify": h.VerifyOTP} {
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"Email":"A@Example.com","OTP":"000000"}`)))
		if w.Code != http.StatusTooManyRequests {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
}
