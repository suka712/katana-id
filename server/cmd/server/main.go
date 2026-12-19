package main

import (
	"context"
	"log"
	"net/http"
	"os"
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
)

func main() {
	godotenv.Load()
	env := config.LoadEnv()

	ctx := context.Background()
	queries, pool, err := db.Connect(ctx, env.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	if err := db.RunMigrations(env.DatabaseURL); err != nil {
		log.Fatal("Failed to run migration: ", err)
	}

	email := resend.NewClient(env.ResendAPIKey)
	auth := auth.NewHandler(queries, email)
	keys := apikeys.NewHandler(pool, auth.SessionEmail)
	agentAuth, err := newAgentAuth(ctx, pool, auth.SessionEmail, env.IssuerURL, env.NatsURL)
	if err != nil {
		log.Fatal(err)
	}
	defer agentAuth.close()

	r := newRouter(env, auth, keys, agentAuth)

	port := os.Getenv("PORT")
	log.Printf("🍊 Server is starting on port %s", port)
	if err := http.ListenAndServe(":"+port, r); err != nil {
		log.Fatal(err)
	}
}

func newRouter(env *config.Env, auth *auth.Handler, keys *apikeys.Handler, agentAuth agentAuth) http.Handler {
	r := chi.NewRouter()

	r.Use(cors.Handler(middleware.CorsOptions()))

	// Outside the limits: a throttled health check would take the server down.
	r.Get("/health", health.Health)
	// Agents call these on every task or tool call, so they skip the 60/minute limit.
	// Verifying is cheap and never touches the database.
	r.Method(http.MethodGet, "/.well-known/jwks.json", agenttoken.JWKSHandler(agentAuth.keys))
	// OAuth discovery (RFC 8414): how a client that knows only the issuer,
	// such as an MCP client, finds the token endpoint and the keys.
	if path, err := agenttoken.MetadataPath(env.IssuerURL); err != nil {
		log.Printf("serving no OAuth metadata: %v", err)
	} else {
		r.Method(http.MethodGet, path, agenttoken.MetadataHandler(agenttoken.MetadataFor(env.IssuerURL)))
	}
	r.Handle("/v1/verify", agentAuth.Verify())

	perIP := func(n int) func(http.Handler) http.Handler {
		return httprate.Limit(n, time.Minute, httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			return httputil.ClientIP(r, env.TrustedProxies), nil
		}))
	}
	r.Group(func(r chi.Router) {
		r.Use(perIP(60))
		routes(r, auth, keys, agentAuth.Handler, env, perIP)
	})
	r.With(perIP(600)).Method(http.MethodPost, "/v1/token", agentAuth.Exchange())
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
