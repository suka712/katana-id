package config

import (
	"log"
	"os"
	"strconv"
)

const (
	DatabaseURL    = "DB_URL"
	Port           = "PORT"
	ResendAPIKey   = "RESEND_API_KEY"
	AllowedOrigins = "ALLOWED_ORIGINS"
	TrustedProxies = "TRUSTED_PROXIES"
)

type Env struct {
	DatabaseURL    string
	Port           string
	ResendAPIKey   string
	AllowedOrigins string
	// TrustedProxies is optional: how many proxies in front of the server add to X-Forwarded-For.
	TrustedProxies int
}

func LoadEnv() *Env {
	required := []string{
		DatabaseURL,
		Port,
		ResendAPIKey,
		AllowedOrigins,
	}

	for _, env := range required {
		if os.Getenv(env) == "" {
			log.Fatalf("Missing required env: %s", env)
		}
	}

	proxies := 0
	if v := os.Getenv(TrustedProxies); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			log.Fatalf("%s must be a whole number, 0 or more", TrustedProxies)
		}
		proxies = n
	}

	return &Env{
		DatabaseURL:    os.Getenv(DatabaseURL),
		Port:           os.Getenv(Port),
		ResendAPIKey:   os.Getenv(ResendAPIKey),
		AllowedOrigins: os.Getenv(AllowedOrigins),
		TrustedProxies: proxies,
	}
}
