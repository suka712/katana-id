package normalize

import (
	"net/http"
	"time"

	"gitlab.com/nauri/katana-id/server/internal/httputil"
	"gitlab.com/nauri/katana-id/server/internal/limits"
)

const day = 24 * time.Hour

// Inputs per day. A batch counts once per item. Windows slide, so "per day" is
// approximate.
var (
	anonymousPerDay = limits.Limit{Name: "inputs-anonymous", Max: 3, Window: day}
	sessionPerDay   = limits.Limit{Name: "inputs-session", Max: 500, Window: day}
	// An API key carries its own limit, and shares the account's with its
	// owner's other keys: revoking a key and creating another doesn't reset it.
	accountPerDay = limits.Limit{Name: "inputs-account", Max: 1000, Window: day}
)

func keyPerDay(k *Key) limits.Limit {
	return limits.Limit{Name: "inputs-key", Max: k.DailyLimit, Window: day}
}

// caller is who a request is counted against. The zero value is anonymous.
type caller struct {
	email string
	key   *Key
}

// exceeded counts n inputs against the caller and reports whether they are over the limit.
func (h *Handler) exceeded(w http.ResponseWriter, r *http.Request, who caller, n int) bool {
	switch {
	case who.key != nil:
		return h.limits.Exceeded(w, r, n, keyPerDay(who.key).For(who.key.ID), accountPerDay.For(who.key.AccountID))
	case who.email != "":
		return h.limits.Exceeded(w, r, n, sessionPerDay.For(who.email))
	}
	return h.limits.Exceeded(w, r, n, anonymousPerDay.For(httputil.ClientIP(r, h.proxies)))
}
