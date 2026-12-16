package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Both handlers must stop at the limit before touching the database or sending mail.
// Queries and EmailClient are nil here, so getting past it would panic.
func TestEmailLimits(t *testing.T) {
	h := NewHandler(nil, nil)
	for range 5 {
		h.verifyLimit.OnLimit(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), "a@example.com")
	}
	h.sendLimit.OnLimit(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), "a@example.com")

	for name, handler := range map[string]http.HandlerFunc{"send": h.SendOTP, "verify": h.VerifyOTP} {
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"Email":"A@Example.com","OTP":"000000"}`)))
		if w.Code != http.StatusTooManyRequests {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
}
