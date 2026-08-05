package config

import (
	"log"
	"os"
)

const (
	DatabaseURL    = "DB_URL"
	Port           = "PORT"
	ResendAPIKey   = "RESEND_API_KEY"
	AllowedOrigins = "ALLOWED_ORIGINS"
)

type Env struct {
	DatabaseURL    string
	Port           string
	ResendAPIKey   string
	AllowedOrigins string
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

	return &Env{
		DatabaseURL:    os.Getenv(DatabaseURL),
		Port:           os.Getenv(Port),
		ResendAPIKey:   os.Getenv(ResendAPIKey),
		AllowedOrigins: os.Getenv(AllowedOrigins),
	}
}
