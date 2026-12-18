// katana-verifier checks agent tokens over HTTP for tools that can't use the
// Go library: run it next to the tool, or behind a proxy's auth check.
//
//	katana-verifier -issuer https://api.katanaid.com -jwks https://api.katanaid.com/.well-known/jwks.json -audience calendar
//
// -jwks may also be a file, which is read once (for benchmarks and tests).
// Revocations reach it once the revocation bus exists (milestone 2).
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	_ "net/http/pprof" // served only on -pprof
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

func main() {
	addr := flag.String("addr", ":8090", "listen address")
	issuer := flag.String("issuer", "", "the issuer to trust (the iss claim)")
	jwks := flag.String("jwks", "", "the issuer's JWKS: an http(s) URL or a file")
	audience := flag.String("audience", "", "audience to check when a request names none")
	cacheSize := flag.Int("cache", 1<<20, "checked tokens to remember; negative turns the cache off")
	pprofAddr := flag.String("pprof", "", "serve Go profiles here, e.g. 127.0.0.1:6060 (off by default)")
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

	mux := http.NewServeMux()
	mux.Handle("/v1/verify", agenttoken.VerifyHandler(v, *audience))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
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
