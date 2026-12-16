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

	"gitlab.com/nauri/katana-id/server/internal/config"
	"gitlab.com/nauri/katana-id/server/internal/db"
	"gitlab.com/nauri/katana-id/server/internal/features/auth"
	"gitlab.com/nauri/katana-id/server/internal/features/health"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize/datetime"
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
	auth := &auth.Handler{Queries: queries, EmailClient: email}

	r := chi.NewRouter()

	r.Use(cors.Handler(middleware.CorsOptions()))
	r.Use(httprate.Limit(60, 1*time.Minute))

	r.Get("/health", health.Health)

	r.Route("/auth", func(r chi.Router) {
		r.With(httprate.Limit(1, 1*time.Minute)).Post("/send-otp", auth.SendOTP)
		r.Post("/verify-otp", auth.VerifyOTP)
		r.Get("/me", auth.Me)
		r.Post("/logout", auth.Logout)
	})

	r.Route("/v1", normalize.NewHandler(normalize.Config{
		Normalizers:    []normalize.Normalizer{datetime.New()},
		SessionEmail:   auth.SessionEmail,
		TrustedProxies: env.TrustedProxies,
	}).Routes)

	port := os.Getenv("PORT")
	log.Printf("🍊 Server is starting on port %s", port)
	if err := http.ListenAndServe(":"+port, r); err != nil {
		log.Fatal(err)
	}
}
