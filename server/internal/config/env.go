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
	RedisURL       = "REDIS_URL"
	RedisPassword  = "REDIS_PASSWORD"
	SigningSecret  = "SIGNING_SECRET"
	SPIFFEBundles  = "SPIFFE_BUNDLES"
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
	// NatsURL is optional: the NATS cluster that carries revocations to
	// verifiers beside the tools, and between nodes without Redis. Empty: a
	// NATS server inside this process, enough for one node.
	NatsURL string
	// MetricsAddr is optional: where to serve Prometheus metrics, such as
	// ":9464". Empty: nowhere. Keep it unreachable from outside.
	MetricsAddr string
	// RedisURL is optional: what several replicas of the server share, rate
	// limits and revocations. Empty: this one runs alone.
	RedisURL string
	// RedisPassword is optional: for keeping it apart from the URL, which isn't
	// a secret without it.
	RedisPassword string
	// SigningSecret is what replicas work out the token signing keys from, so
	// that they have the same ones, and keep them over a restart: at least 32
	// random characters. Needed with RedisURL. Empty: random keys, gone when
	// the process stops.
	SigningSecret string
	// SPIFFEBundles is optional: whose workloads grants may name, as
	// "acme.com=https://spire.acme.com:8443" with commas in between. Each URL
	// serves that trust domain's bundle.
	SPIFFEBundles string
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

	if os.Getenv(RedisURL) != "" && os.Getenv(SigningSecret) == "" {
		fatal(RedisURL + " needs " + SigningSecret + ": without it, replicas refuse each other's tokens")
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
		RedisURL:       os.Getenv(RedisURL),
		RedisPassword:  os.Getenv(RedisPassword),
		SigningSecret:  os.Getenv(SigningSecret),
		SPIFFEBundles:  os.Getenv(SPIFFEBundles),
	}
}

func fatal(msg string) {
	slog.Error(msg)
	os.Exit(1)
}
