package normalize

import (
	"net/http"
	"time"

	"github.com/go-chi/httprate"

	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

// Inputs per day. A batch counts once per item. API keys carry their own limit,
// and also share keysPerAccountPerDay with their owner's other keys.
const (
	anonymousPerDay      = 3
	sessionPerDay        = 500
	keysPerAccountPerDay = 1000
)

// limits counts inputs in memory, so counts reset on restart and aren't shared
// between instances. httprate uses a sliding window, so "per day" is approximate.
type limits struct {
	anonymous, session, keys, accounts *httprate.RateLimiter
	proxies                            int
}

func newLimits(proxies int) *limits {
	return &limits{
		anonymous: httprate.NewRateLimiter(anonymousPerDay, 24*time.Hour),
		session:   httprate.NewRateLimiter(sessionPerDay, 24*time.Hour),
		keys:      httprate.NewRateLimiter(1, 24*time.Hour), // replaced by each key's limit
		accounts:  httprate.NewRateLimiter(keysPerAccountPerDay, 24*time.Hour),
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
		return l.keyExceeded(w, r, who.key)
	case who.email != "":
		return l.session.OnLimit(w, r, who.email)
	}
	return l.anonymous.OnLimit(w, r, httputil.ClientIP(r, l.proxies))
}

// keyExceeded counts against the key and its account. Account counts belong to
// the user, so revoking a key and creating another doesn't reset them.
func (l *limits) keyExceeded(w http.ResponseWriter, r *http.Request, k *Key) bool {
	onKey := func(w http.ResponseWriter) bool {
		ctx := httprate.WithRequestLimit(r.Context(), k.DailyLimit)
		return l.keys.OnLimit(w, r.WithContext(ctx), k.ID)
	}
	onAccount := func(w http.ResponseWriter) bool { return l.accounts.OnLimit(w, r, k.AccountID) }

	// Check the one with less left first: the caller gets its headers, and a
	// rejected request isn't counted against the other.
	_, keyUsed, _ := l.keys.Status(k.ID)
	_, accountUsed, _ := l.accounts.Status(k.AccountID)
	first, second := onKey, onAccount
	if keysPerAccountPerDay-accountUsed < float64(k.DailyLimit)-keyUsed {
		first, second = onAccount, onKey
	}
	return first(w) || second(noHeaders{w})
}

// noHeaders drops the rate limit headers a limiter sets.
type noHeaders struct{ http.ResponseWriter }

func (noHeaders) Header() http.Header { return http.Header{} }
