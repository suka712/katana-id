// katana-verifier checks agent tokens over HTTP for tools that can't use the
// Go library: run it next to the tool, or behind a proxy's auth check.
//
//	katana-verifier -issuer https://api.katanaid.com -jwks https://api.katanaid.com/.well-known/jwks.json -audience calendar
//
// -jwks may also be a file, which is read once (for benchmarks and tests).
//
// With -nats it follows the revocation bus: it reads every revocation that
// still matters before it takes requests, then applies each new one as it
// comes. Without it, revoked tokens pass until they expire. If the bus is
// unreachable for longer than -max-stale, it refuses every token (503,
// revocations_stale) rather than accept ones that may have been revoked
// meanwhile; the default, 0, keeps checking with what it has.
//
// With -policy it also decides whether a good token may do what is asked:
// the tool sends the action in Katana-Action and, if the rules need it, the
// resource in Katana-Resource as a JSON object. Requests the policy doesn't
// allow get 403 denied. SIGHUP reads the file again; if the new rules don't
// compile, the old ones stay in force.
//
// With -audit (and -nats) it records every answer as an audit event on the
// bus: the token's user, agent, task and id, the action and the rule that
// decided, and the outcome. katana-audit moves them into ClickHouse.
// Recording never holds up an answer; see package audit.
//
// With -rate-agent or -rate-user it also caps how fast agents act: each
// agent of each user, and each user's agents together, get a token bucket
// (10/s, 600/m, or 10/s:50 with a burst of 50). A request over the limit
// gets 429 rate_limited and Retry-After; every request with a good token
// counts, whatever the policy says. With -nats, verifiers in the same
// -rate-group share what they use every 100 ms, so a fleet allows about
// the limit, not the limit once per verifier; see package ratelimit.
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	_ "net/http/pprof" // served only on -pprof
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/policy"
	"gitlab.com/nauri/katana-id/server/ratelimit"
	"gitlab.com/nauri/katana-id/server/revbus"
)

func main() {
	addr := flag.String("addr", ":8090", "listen address")
	issuer := flag.String("issuer", "", "the issuer to trust (the iss claim)")
	jwks := flag.String("jwks", "", "the issuer's JWKS: an http(s) URL or a file")
	audience := flag.String("audience", "", "audience to check when a request names none")
	cacheSize := flag.Int("cache", 1<<20, "checked tokens to remember; negative turns the cache off")
	pprofAddr := flag.String("pprof", "", "serve Go profiles here, e.g. 127.0.0.1:6060 (off by default)")
	natsURL := flag.String("nats", "", "the revocation bus: NATS server URLs, comma-separated")
	maxStale := flag.Duration("max-stale", 0, "refuse every token once the bus has been unreachable this long; 0 never does")
	policyFile := flag.String("policy", "", "rules deciding what each good token may do (see package policy); SIGHUP reloads")
	auditOn := flag.Bool("audit", false, "record every answer as an audit event on the bus (needs -nats)")
	node := flag.String("node", "", "this verifier's name in audit events (default: the host name)")
	rateAgent := flag.String("rate-agent", "", "cap each agent of each user, e.g. 10/s, 600/m or 10/s:50 (rate, then burst)")
	rateUser := flag.String("rate-user", "", "cap all of one user's agents together, in the same form")
	rateGroup := flag.String("rate-group", "", "with -nats, verifiers in one group share their limits (default: the -audience)")
	flag.Parse()
	if *pprofAddr != "" {
		go func() { log.Println(http.ListenAndServe(*pprofAddr, nil)) }() // DefaultServeMux: profiles only
	}
	if *issuer == "" || *jwks == "" || *auditOn && *natsURL == "" {
		flag.Usage()
		os.Exit(2)
	}

	stop := make(chan struct{})
	var keys agenttoken.KeySource
	if strings.HasPrefix(*jwks, "http://") || strings.HasPrefix(*jwks, "https://") {
		rk, err := agenttoken.NewRemoteKeys(context.Background(), *jwks)
		if err != nil {
			log.Fatalf("fetch JWKS: %v", err)
		}
		go rk.RefreshEvery(5*time.Minute, stop, func(err error) { log.Printf("refresh JWKS: %v", err) })
		keys = rk
	} else {
		data, err := os.ReadFile(*jwks)
		if err != nil {
			log.Fatal(err)
		}
		set, err := agenttoken.ParseJWKS(data)
		if err != nil {
			log.Fatal(err)
		}
		keys = set
	}

	v := agenttoken.NewVerifier(agenttoken.Config{Issuer: *issuer, Keys: keys, CacheSize: *cacheSize})
	go v.SweepEvery(time.Minute, stop)

	var opts []agenttoken.HandlerOption
	if *policyFile != "" {
		p, err := loadPolicy(*policyFile)
		if err != nil {
			log.Fatal(err)
		}
		live := policy.NewLive(p)
		go reloadOnHangup(*policyFile, live, stop)
		opts = append(opts, agenttoken.WithAuthorizer(live.Authorizer()))
	}
	var nc *nats.Conn
	if *natsURL != "" {
		var err error
		nc, err = nats.Connect(*natsURL, nats.Name("katana-verifier"), nats.MaxReconnects(-1))
		if err != nil {
			log.Fatalf("bus: %v", err)
		}
	}
	var em *audit.Emitter
	if *auditOn {
		em = startAudit(nc, *node, *policyFile != "")
		opts = append(opts, agenttoken.WithRecorder(recorder(em, *policyFile != "")))
	}
	var syncer *ratelimit.Syncer
	if *rateAgent != "" || *rateUser != "" {
		lim, err := newLimiter(*rateAgent, *rateUser)
		if err != nil {
			log.Fatal(err)
		}
		if nc != nil {
			group := *rateGroup
			if group == "" {
				group = cmp.Or(subjectSafe(*audience), "default")
			}
			if syncer, err = ratelimit.Sync(nc, lim, group, 0); err != nil {
				log.Fatalf("rate limits: %v", err)
			}
			log.Printf("rate limits: sharing with group %s", group)
		}
		opts = append(opts, agenttoken.WithLimiter(func(c *agenttoken.Claims) (bool, time.Duration) {
			return lim.Allow(c.Subject, c.Actor.Subject)
		}))
	}
	verify := agenttoken.VerifyHandler(v, *audience, opts...)
	stale := func() time.Duration { return 0 }
	if nc != nil {
		f := follow(nc, v, stop)
		stale = f.Down
		if *maxStale > 0 {
			verify = refuseWhenStale(verify, f, *maxStale)
		}
	}

	mux := http.NewServeMux()
	mux.Handle("/v1/verify", verify)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if d := stale(); *maxStale > 0 && d > *maxStale {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintf(w, "revocation bus unreachable for %s\n", d.Round(time.Second))
			return
		}
		w.Write([]byte("ok"))
	})
	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute}

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(ctx) // the last answers, then the last events, then the bus
		if em != nil {
			st := em.Close(ctx)
			log.Printf("audit: %d events, %d published, %d dropped", st.Emitted, st.Published, st.Dropped)
		}
		if syncer != nil {
			syncer.Close() // what was used since the last report
		}
		close(stop)
		if nc != nil {
			nc.Close()
		}
	}()
	log.Printf("katana-verifier on %s, trusting %s", *addr, *issuer)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
	<-stopped // the last events are out
}

func loadPolicy(path string) (*policy.Policy, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p, err := policy.Compile(string(src))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

func reloadOnHangup(path string, live *policy.Live, stop chan struct{}) {
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	for {
		select {
		case <-stop:
			return
		case <-hup:
			p, err := loadPolicy(path)
			if err != nil {
				log.Printf("policy: kept the rules in force: %v", err)
				continue
			}
			live.Set(p)
			log.Printf("policy: reloaded %s", path)
		}
	}
}

func startAudit(nc *nats.Conn, node string, decides bool) *audit.Emitter {
	if node == "" {
		h, err := os.Hostname()
		if err != nil {
			log.Fatalf("audit: %v (name this verifier with -node)", err)
		}
		node = h
	}
	node = subjectSafe(node)
	js, err := jetstream.New(nc)
	if err != nil {
		log.Fatalf("audit: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	em, err := audit.NewEmitter(ctx, js, audit.EmitterOptions{Node: node}, audit.StreamOptions{})
	if err != nil {
		log.Fatalf("audit: %v", err)
	}
	log.Printf("audit: recording as %s", em.Node())
	return em
}

// subjectSafe keeps letters, digits, - and _, for names that go into NATS
// subjects; anything else becomes _.
func subjectSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, s)
}

func newLimiter(agent, user string) (*ratelimit.Limiter, error) {
	var l ratelimit.Limits
	var err error
	if agent != "" {
		if l.Agent, err = ratelimit.ParseLimit(agent); err != nil {
			return nil, err
		}
	}
	if user != "" {
		if l.User, err = ratelimit.ParseLimit(user); err != nil {
			return nil, err
		}
	}
	log.Printf("rate limits: each agent %s, each user %s", orNone(l.Agent), orNone(l.User))
	return ratelimit.New(l)
}

func orNone(l ratelimit.Limit) string {
	if l.Rate == 0 {
		return "none"
	}
	return l.String()
}

// recorder turns each answer into an event: a decide event when a policy
// judged a good token, a verify event otherwise.
func recorder(em *audit.Emitter, decides bool) func(*agenttoken.Outcome) {
	return func(o *agenttoken.Outcome) {
		e := audit.Event{Kind: audit.KindVerify, Outcome: o.Code, Audience: o.Audience, Rule: o.Rule}
		if c := o.Claims; c != nil {
			e.User, e.Agent, e.Task, e.TokenID = c.Subject, c.Actor.Subject, c.TaskID, c.ID
			if decides {
				e.Action = o.Request.Header.Get("Katana-Action")
				if o.Code != "rate_limited" { // limited before the policy ran
					e.Kind = audit.KindDecide
				}
			}
		}
		em.Emit(e)
	}
}

// follow follows the revocation bus and waits until every revocation that
// still matters is applied: until then the verifier could accept a revoked
// token.
func follow(nc *nats.Conn, v *agenttoken.Verifier, stop chan struct{}) *revbus.Follower {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-stop
		cancel()
	}()
	f, err := revbus.Follow(ctx, nc, v, nil)
	if err != nil {
		log.Fatalf("revocation bus: %v", err)
	}
	select {
	case <-f.Ready():
		log.Printf("revocation bus: caught up, %d revocations applied", f.Applied())
	case <-time.After(30 * time.Second):
		log.Fatal("revocation bus: not caught up after 30s")
	}
	return f
}

func refuseWhenStale(next http.Handler, f *revbus.Follower, limit time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.Down() > limit {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"active":false,"error":"revocations_stale"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
