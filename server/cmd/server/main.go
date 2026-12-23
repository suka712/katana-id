package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	"github.com/resend/resend-go/v3"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/config"
	"gitlab.com/nauri/katana-id/server/internal/db"
	gendb "gitlab.com/nauri/katana-id/server/internal/db/generated"
	"gitlab.com/nauri/katana-id/server/internal/features/agents"
	"gitlab.com/nauri/katana-id/server/internal/features/apikeys"
	"gitlab.com/nauri/katana-id/server/internal/features/auth"
	"gitlab.com/nauri/katana-id/server/internal/features/health"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize/datetime"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
	"gitlab.com/nauri/katana-id/server/internal/limits"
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

	rdb, err := connectRedis(env.RedisURL, env.RedisPassword)
	if err != nil {
		return err
	}
	if rdb != nil {
		defer rdb.Close()
	}

	metrics := obs.NewMetrics()
	// Not ctx: the last requests still revoke tokens while the server drains.
	h, agentAuth, err := newRouter(context.WithoutCancel(ctx), env, queries, pool, rdb, metrics)
	if err != nil {
		return err
	}
	defer agentAuth.close()

	srv := &http.Server{
		Addr: ":" + env.Port, Handler: h,
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute,
	}
	srv.RegisterOnShutdown(agentAuth.feed.Close) // or its connections would hold the server up
	failed := make(chan error, 2)
	go func() { failed <- srv.ListenAndServe() }()
	if env.MetricsAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("GET /metrics", metrics.Handler())
		internal := &http.Server{Addr: env.MetricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		go func() { failed <- internal.ListenAndServe() }()
		defer internal.Close()
	}
	slog.Info("listening", "port", env.Port, "metrics", env.MetricsAddr, "shares_state", rdb != nil)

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

// connectRedis returns nil without a URL: this server runs alone. It doesn't
// wait for Redis: the server can do without it for a while.
func connectRedis(url, password string) (*redis.Client, error) {
	if url == "" {
		return nil, nil
	}
	o, err := redis.ParseURL(url)
	if err != nil {
		return nil, errors.New("REDIS_URL is not a redis:// or rediss:// URL") // err may quote its password
	}
	if password != "" {
		o.Password = password
	}
	o.ContextTimeoutEnabled = true
	o.DialTimeout, o.DialerRetries, o.MaxRetries = time.Second, 1, 1
	redis.SetLogger(redisLog{})
	return redis.NewClient(o), nil
}

// redisLog puts what the Redis client has to say in the server's log. Its
// users report the errors that matter themselves.
type redisLog struct{}

func (redisLog) Printf(ctx context.Context, format string, v ...any) {
	slog.DebugContext(ctx, "redis: "+fmt.Sprintf(format, v...))
}

// newRouter builds the API. rdb is nil for a server that runs alone.
func newRouter(ctx context.Context, env *config.Env, queries *gendb.Queries, pool *pgxpool.Pool, rdb *redis.Client, metrics *obs.Metrics) (http.Handler, agentAuth, error) {
	lim := limits.New(rdb)
	metrics.Limits(lim)
	auth := auth.NewHandler(queries, resend.NewClient(env.ResendAPIKey), lim)
	keys := apikeys.NewHandler(pool, auth.SessionEmail, lim)
	agentAuth, err := newAgentAuth(ctx, env, pool, rdb, auth.SessionEmail, metrics)
	if err != nil {
		return nil, agentAuth, err
	}
	r := chi.NewRouter()

	r.Use(obs.HTTP{
		Metrics: metrics,
		Route:   func(r *http.Request) string { return chi.RouteContext(r.Context()).RoutePattern() },
		Quiet:   map[string]bool{"/health": true, "/v1/verify": true, "/.well-known/jwks.json": true, "/v1/revocations": true},
		Public:  true,
		Streams: map[string]bool{"/v1/revocations": true},
	}.Wrap)
	r.Use(cors.Handler(middleware.CorsOptions()))

	// Outside the limits: a throttled health check would take the server down.
	r.Get("/health", health.Health)
	// Agents call these on every task or tool call, so they skip the 60/minute limit.
	// Verifying is cheap and never touches the database.
	r.Method(http.MethodGet, "/.well-known/jwks.json", agenttoken.JWKSHandler(agentAuth.keys))
	r.Handle("/v1/verify", agentAuth.Verify(agenttoken.WithRecorder(metrics.Verified), agenttoken.WithStages(obs.Stages)))

	perIP := func(name string, n int) func(http.Handler) http.Handler {
		return lim.Middleware(limits.Limit{Name: name, Max: n, Window: time.Minute}, func(r *http.Request) string {
			return httputil.ClientIP(r, env.TrustedProxies)
		})
	}
	r.Group(func(r chi.Router) {
		r.Use(perIP("ip", 60))
		routes(r, auth, keys, agentAuth.Handler, env, lim, perIP)
	})
	r.With(perIP("ip-token", 600)).Method(http.MethodPost, "/v1/token", agentAuth.Exchange(agenttoken.WithExchangeRecorder(metrics.Issued)))
	r.With(perIP("ip-revoke", 600)).Post("/v1/revoke", agentAuth.RevokeToken)
	r.With(perIP("ip-feed", 600)).Method(http.MethodGet, "/v1/revocations", agentAuth.feed)
	return r, agentAuth, nil
}

func routes(r chi.Router, auth *auth.Handler, keys *apikeys.Handler, agentAuth *agents.Handler, env *config.Env, lim *limits.Limiter, perIP func(string, int) func(http.Handler) http.Handler) {
	r.Route("/auth", func(r chi.Router) {
		r.With(perIP("ip-send-otp", 5)).Post("/send-otp", auth.SendOTP)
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
			Limits:         lim,
		}).Routes(r)
	})
}
