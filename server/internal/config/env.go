package config

import (
	"log/slog"
	"os"
	"strconv"
)

const (
	DatabaseURL    = "DB_URL"
	Port           = "PORT"
	ResendAPIKey   = "RESEND_API_KEY"
	AllowedOrigins = "ALLOWED_ORIGINS"
	TrustedProxies = "TRUSTED_PROXIES"
	IssuerURL      = "ISSUER_URL"
	NatsURL        = "NATS_URL"
	MetricsAddr    = "METRICS_ADDR"
)

type Env struct {
	DatabaseURL    string
	Port           string
	ResendAPIKey   string
	AllowedOrigins string
	// TrustedProxies is optional: how many proxies in front of the server add to X-Forwarded-For.
	TrustedProxies int
	// IssuerURL is optional: the iss claim in agent tokens. Default https://api.katanaid.com.
	IssuerURL string
	// NatsURL is optional: the NATS cluster that carries revocations between
	// Katana nodes and verifiers. Empty: a NATS server inside this process,
	// enough for one node.
	NatsURL string
	// MetricsAddr is optional: where to serve Prometheus metrics, such as
	// ":9464". Empty: nowhere. Keep it unreachable from outside.
	MetricsAddr string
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
			fatal("missing required env " + env)
		}
	}

	proxies := 0
	if v := os.Getenv(TrustedProxies); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			fatal(TrustedProxies + " must be a whole number, 0 or more")
		}
		proxies = n
	}

	issuer := os.Getenv(IssuerURL)
	if issuer == "" {
		issuer = "https://api.katanaid.com"
	}

	return &Env{
		DatabaseURL:    os.Getenv(DatabaseURL),
		Port:           os.Getenv(Port),
		ResendAPIKey:   os.Getenv(ResendAPIKey),
		AllowedOrigins: os.Getenv(AllowedOrigins),
		TrustedProxies: proxies,
		IssuerURL:      issuer,
		NatsURL:        os.Getenv(NatsURL),
		MetricsAddr:    os.Getenv(MetricsAddr),
	}
}

func fatal(msg string) {
	slog.Error(msg)
	os.Exit(1)
}
