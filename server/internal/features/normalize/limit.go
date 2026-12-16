package normalize

import (
	"net/http"
	"time"

	"github.com/go-chi/httprate"

	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

// Inputs per day. A batch counts once per item. API keys carry their own limit.
const (
	anonymousPerDay = 3
	sessionPerDay   = 500
)

// limits counts inputs in memory, so counts reset on restart and aren't shared
// between instances. httprate uses a sliding window, so "per day" is approximate.
type limits struct {
	anonymous, session, keys *httprate.RateLimiter
	proxies                  int
}

func newLimits(proxies int) *limits {
	return &limits{
		anonymous: httprate.NewRateLimiter(anonymousPerDay, 24*time.Hour),
		session:   httprate.NewRateLimiter(sessionPerDay, 24*time.Hour),
		keys:      httprate.NewRateLimiter(1, 24*time.Hour), // replaced by each key's limit
		proxies:   proxies,
	}
}

// caller is who a request is counted against. The zero value is anonymous.
type caller struct {
	email string
	key   *Key
}

// exceeded counts n inputs against the caller and reports whether they are over the limit.
func (l *limits) exceeded(w http.ResponseWriter, r *http.Request, who caller, n int) bool {
	r = r.WithContext(httprate.WithIncrement(r.Context(), n))
	switch {
	case who.key != nil:
		r = r.WithContext(httprate.WithRequestLimit(r.Context(), who.key.DailyLimit))
		return l.keys.OnLimit(w, r, who.key.ID)
	case who.email != "":
		return l.session.OnLimit(w, r, who.email)
	}
	return l.anonymous.OnLimit(w, r, httputil.ClientIP(r, l.proxies))
}
