package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the full runtime configuration for the control plane.
// Everything is sourced from environment variables (decision D10).
// Secrets live in env too; see the discipline enforced in package secret.
type Config struct {
	PG      Postgres
	Redis   Redis
	Session Session
	KC      Keycloak
	Gateway Gateway
	JWT     JWT
}

type Postgres struct {
	Host     string
	Port     int
	DB       string
	User     string
	Password string // secret
	// PoolMax is the max open connections; sensible default when unset.
	PoolMax int
	// ConnectTimeout bounds the initial dial during fail-fast checks.
	ConnectTimeout time.Duration
}

// DSN renders a pgx-compatible connection string.
func (p Postgres) DSN() string {
	return fmt.Sprintf(
		"host=%s port=%d dbname=%s user=%s password=%s sslmode=disable pool_max_conns=%d",
		p.Host, p.Port, p.DB, p.User, p.Password, p.PoolMax,
	)
}

type Redis struct {
	Addr     string
	Password string // secret
	DB       int
}

type Session struct {
	TTL time.Duration
}

type Keycloak struct {
	Issuer       string
	ClientID     string
	ClientSecret string // secret
	RedirectURI  string
}

type Gateway struct {
	BaseDomain     string
	ReservedPrefix string // default "team"
	CaddyAdmin     string // default "127.0.0.1:2019"
	DNSProvider    string // empty => on-demand TLS
	// CookieName / CookieSecure control the session cookie.
	CookieName   string
	CookieSecure bool
}

type JWT struct {
	// SigningKeyPEM is the raw PEM private key (RS256 or ES256).
	SigningKeyPEM string // secret
	// KeyID is the JWKS kid advertised for this key.
	KeyID string
	// Exp bounds issued token lifetime (<= 5m per D2).
	Exp time.Duration
}

// SecretEnvKeys enumerates env vars that carry secrets. Package secret uses
// this to scrub them from any diagnostic env dump.
var SecretEnvKeys = []string{
	"PG_PASSWORD",
	"REDIS_PASSWORD",
	"KC_CLIENT_SECRET",
	"JWT_SIGNING_KEY",
}

// Load reads and validates all configuration from the environment.
// Any missing required value or malformed number returns an error so the
// caller can fail fast (decision D10).
func Load() (*Config, error) {
	var missing []string
	req := func(key string) string {
		v := os.Getenv(key)
		if v == "" {
			missing = append(missing, key)
		}
		return v
	}

	cfg := &Config{}

	cfg.PG.Host = req("PG_HOST")
	cfg.PG.DB = req("PG_DB")
	cfg.PG.User = req("PG_USER")
	cfg.PG.Password = req("PG_PASSWORD")

	cfg.Redis.Addr = req("REDIS_ADDR")
	cfg.Redis.Password = os.Getenv("REDIS_PASSWORD") // optional

	cfg.KC.Issuer = req("KC_ISSUER")
	cfg.KC.ClientID = req("KC_CLIENT_ID")
	cfg.KC.ClientSecret = req("KC_CLIENT_SECRET")
	cfg.KC.RedirectURI = req("KC_REDIRECT_URI")

	cfg.Gateway.BaseDomain = req("BASE_DOMAIN")
	cfg.JWT.SigningKeyPEM = req("JWT_SIGNING_KEY")

	// Numeric / optional values with defaults.
	var err error
	if cfg.PG.Port, err = intEnv("PG_PORT", 5432); err != nil {
		return nil, err
	}
	if cfg.PG.PoolMax, err = intEnv("PG_POOL_MAX", 10); err != nil {
		return nil, err
	}
	if cfg.PG.ConnectTimeout, err = durEnv("PG_CONNECT_TIMEOUT", 5*time.Second); err != nil {
		return nil, err
	}
	if cfg.Redis.DB, err = intEnv("REDIS_DB", 0); err != nil {
		return nil, err
	}
	if cfg.Session.TTL, err = durEnv("SESSION_TTL", 12*time.Hour); err != nil {
		return nil, err
	}
	if cfg.JWT.Exp, err = durEnv("JWT_EXP", 5*time.Minute); err != nil {
		return nil, err
	}
	if cfg.JWT.Exp > 5*time.Minute {
		return nil, fmt.Errorf("JWT_EXP must be <= 5m, got %s", cfg.JWT.Exp)
	}

	cfg.JWT.KeyID = envOr("JWT_KEY_ID", "k1")
	cfg.Gateway.ReservedPrefix = envOr("RESERVED_PREFIX", "team")
	cfg.Gateway.CaddyAdmin = envOr("CADDY_ADMIN", "127.0.0.1:2019")
	cfg.Gateway.DNSProvider = os.Getenv("DNS_PROVIDER") // empty => on-demand
	cfg.Gateway.CookieName = envOr("COOKIE_NAME", "team_session")
	cfg.Gateway.CookieSecure = boolEnv("COOKIE_SECURE", true)

	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required env vars: %s", strings.Join(missing, ", "))
	}
	return cfg, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func intEnv(key string, def int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("env %s: invalid int %q: %w", key, v, err)
	}
	return n, nil
}

func durEnv(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("env %s: invalid duration %q: %w", key, v, err)
	}
	return d, nil
}

func boolEnv(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	return v == "1" || strings.EqualFold(v, "true")
}
