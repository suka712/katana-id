package normalize

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/go-chi/httprate"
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
	return l.anonymous.OnLimit(w, r, clientIP(r, l.proxies))
}

// clientIP returns the caller's address. proxies is how many trusted proxies sit in
// front of the server: each appends one X-Forwarded-For entry, so only that many
// entries from the right can be believed. With 0 the header is ignored, since
// anyone could set it to dodge the limit.
func clientIP(r *http.Request, proxies int) string {
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	if proxies > 0 {
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if len(hops) >= proxies {
			if hop := strings.TrimSpace(hops[len(hops)-proxies]); hop != "" {
				ip = hop
			}
		}
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is6() {
		// One household usually holds a whole /64.
		if p, err := addr.Prefix(64); err == nil {
			return p.String()
		}
	}
	return addr.String()
}
