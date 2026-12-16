package normalize

import (
	"net/http"
	"time"

	"github.com/go-chi/httprate"

	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

// Inputs per day. A batch counts once per item.
const (
	anonymousPerDay = 3
	sessionPerDay   = 500
)

// limits counts inputs in memory, so counts reset on restart and aren't shared
// between instances. httprate uses a sliding window, so "per day" is approximate.
type limits struct {
	anonymous, session *httprate.RateLimiter
	proxies            int
}

func newLimits(proxies int) *limits {
	return &limits{
		anonymous: httprate.NewRateLimiter(anonymousPerDay, 24*time.Hour),
		session:   httprate.NewRateLimiter(sessionPerDay, 24*time.Hour),
		proxies:   proxies,
	}
}

// exceeded counts n inputs against the caller and reports whether they are over the limit.
func (l *limits) exceeded(w http.ResponseWriter, r *http.Request, email string, n int) bool {
	r = r.WithContext(httprate.WithIncrement(r.Context(), n))
	if email != "" {
		return l.session.OnLimit(w, r, email)
	}
	return l.anonymous.OnLimit(w, r, httputil.ClientIP(r, l.proxies))
}
