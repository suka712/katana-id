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
package main

import (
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

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/policy"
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
	flag.Parse()
	if *pprofAddr != "" {
		go func() { log.Println(http.ListenAndServe(*pprofAddr, nil)) }() // DefaultServeMux: profiles only
	}
	if *issuer == "" || *jwks == "" {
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
	verify := agenttoken.VerifyHandler(v, *audience, opts...)
	stale := func() time.Duration { return 0 }
	if *natsURL != "" {
		f := follow(*natsURL, v, stop)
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

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		close(stop)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}()
	log.Printf("katana-verifier on %s, trusting %s", *addr, *issuer)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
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

// follow connects to the bus and waits until every revocation that still
// matters is applied: until then the verifier could accept a revoked token.
func follow(url string, v *agenttoken.Verifier, stop chan struct{}) *revbus.Follower {
	nc, err := nats.Connect(url, nats.Name("katana-verifier"), nats.MaxReconnects(-1))
	if err != nil {
		log.Fatalf("revocation bus: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-stop
		cancel()
		nc.Close()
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
