package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"
	"github.com/go-chi/httprate"
	"github.com/joho/godotenv"
	"github.com/resend/resend-go/v3"

	"gitlab.com/nauri/katana-id/server/agenttoken"

	"gitlab.com/nauri/katana-id/server/internal/config"
	"gitlab.com/nauri/katana-id/server/internal/db"
	"gitlab.com/nauri/katana-id/server/internal/features/agents"
	"gitlab.com/nauri/katana-id/server/internal/features/apikeys"
	"gitlab.com/nauri/katana-id/server/internal/features/auth"
	"gitlab.com/nauri/katana-id/server/internal/features/health"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize/datetime"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
	"gitlab.com/nauri/katana-id/server/internal/middleware"
	"gitlab.com/nauri/katana-id/server/internal/obs"
)

// drain is how long requests under way get to finish when the server stops.
const drain = 10 * time.Second

func main() {
	godotenv.Load()
	obs.SetupLogs(os.Stderr, "katana-server")
	env := config.LoadEnv()
	if err := run(env); err != nil {
		obs.Fatal("server stopped", err)
	}
}

func run(env *config.Env) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	flushTraces, err := obs.SetupTraces(ctx, "katana-server")
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		flushTraces(ctx)
	}()

	queries, pool, err := db.Connect(ctx, env.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.RunMigrations(env.DatabaseURL); err != nil {
		return err
	}

	metrics := obs.NewMetrics()
	email := resend.NewClient(env.ResendAPIKey)
	auth := auth.NewHandler(queries, email)
	keys := apikeys.NewHandler(pool, auth.SessionEmail)
	// Not ctx: the last requests still revoke tokens while the server drains.
	agentAuth, err := newAgentAuth(context.WithoutCancel(ctx), pool, auth.SessionEmail, env.IssuerURL, env.NatsURL, metrics)
	if err != nil {
		return err
	}
	defer agentAuth.close()

	srv := &http.Server{
		Addr: ":" + env.Port, Handler: newRouter(env, auth, keys, agentAuth, metrics),
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute,
	}
	failed := make(chan error, 2)
	go func() { failed <- srv.ListenAndServe() }()
	if env.MetricsAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("GET /metrics", metrics.Handler())
		internal := &http.Server{Addr: env.MetricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		go func() { failed <- internal.ListenAndServe() }()
		defer internal.Close()
	}
	slog.Info("listening", "port", env.Port, "metrics", env.MetricsAddr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("stopping: finishing the requests under way")
	done, cancel := context.WithTimeout(context.Background(), drain)
	defer cancel()
	if err := srv.Shutdown(done); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newRouter(env *config.Env, auth *auth.Handler, keys *apikeys.Handler, agentAuth agentAuth, metrics *obs.Metrics) http.Handler {
	r := chi.NewRouter()

	r.Use(obs.HTTP{
		Metrics: metrics,
		Route:   func(r *http.Request) string { return chi.RouteContext(r.Context()).RoutePattern() },
		Quiet:   map[string]bool{"/health": true, "/v1/verify": true, "/.well-known/jwks.json": true},
		Public:  true,
	}.Wrap)
	r.Use(cors.Handler(middleware.CorsOptions()))

	// Outside the limits: a throttled health check would take the server down.
	r.Get("/health", health.Health)
	// Agents call these on every task or tool call, so they skip the 60/minute limit.
	// Verifying is cheap and never touches the database.
	r.Method(http.MethodGet, "/.well-known/jwks.json", agenttoken.JWKSHandler(agentAuth.keys))
	r.Handle("/v1/verify", agentAuth.Verify(agenttoken.WithRecorder(metrics.Verified), agenttoken.WithStages(obs.Stages)))

	perIP := func(n int) func(http.Handler) http.Handler {
		return httprate.Limit(n, time.Minute, httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			return httputil.ClientIP(r, env.TrustedProxies), nil
		}))
	}
	r.Group(func(r chi.Router) {
		r.Use(perIP(60))
		routes(r, auth, keys, agentAuth.Handler, env, perIP)
	})
	r.With(perIP(600)).Method(http.MethodPost, "/v1/token", agentAuth.Exchange(agenttoken.WithExchangeRecorder(metrics.Issued)))
	r.With(perIP(600)).Post("/v1/revoke", agentAuth.RevokeToken)
	return r
}

func routes(r chi.Router, auth *auth.Handler, keys *apikeys.Handler, agentAuth *agents.Handler, env *config.Env, perIP func(int) func(http.Handler) http.Handler) {
	r.Route("/auth", func(r chi.Router) {
		r.With(perIP(5)).Post("/send-otp", auth.SendOTP)
		r.Post("/verify-otp", auth.VerifyOTP)
		r.Get("/me", auth.Me)
		r.Post("/logout", auth.Logout)
	})

	r.Route("/v1", func(r chi.Router) {
		r.Route("/api-keys", keys.Routes)
		r.Route("/grants", agentAuth.GrantRoutes)
		r.Post("/agent-tokens/revoke", agentAuth.RevokeAll)
		normalize.NewHandler(normalize.Config{
			Normalizers:    []normalize.Normalizer{datetime.New()},
			SessionEmail:   auth.SessionEmail,
			LookupKey:      keys.Lookup,
			TrustedProxies: env.TrustedProxies,
		}).Routes(r)
	})
}
