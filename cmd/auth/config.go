package main

import (
	"log/slog"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/config"
	"github.com/yuhrao/paymentos/internal/platform/logging"
)

// Config is everything the auth service reads from its environment.
type Config struct {
	Env                string
	HTTPAddr           string
	ShutdownTimeout    time.Duration
	DrainDelay         time.Duration // how long readiness fails before we stop
	LogLevel           slog.Level
	LogFormat          string
	DatabaseURL        string
	DBMaxConns         int
	PrivateKeyFilePath string
	AccessTokenTTL     time.Duration
	RefreshTokenTTL    time.Duration
	TLSDir             string // our certificate and key, and our CA's: for mTLS
	InternalAddr       string // the internal routes, over mTLS
}

func loadconfig(env *config.Env) (Config, error) {
	cfg := Config{
		Env:                env.OneOf("APP_ENV", "development", "development", "production"),
		HTTPAddr:           env.String("AUTH_HTTP_ADDR", ":8082"),
		ShutdownTimeout:    env.Duration("AUTH_SHUTDOWN_TIMEOUT", 10*time.Second),
		DrainDelay:         env.Duration("AUTH_DRAIN_DELAY", 0),
		LogLevel:           config.Parse(env, "LOG_LEVEL", slog.LevelInfo, logging.ParseLevel),
		DatabaseURL:        env.Required("AUTH_DATABASE_URL"),
		DBMaxConns:         env.Int("AUTH_DB_MAX_CONNS", 10),
		PrivateKeyFilePath: env.Required("AUTH_PRIVATE_KEY_FILE_PATH"),
		AccessTokenTTL:     env.Duration("AUTH_ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL:    env.Duration("AUTH_REFRESH_TOKEN_TTL", 30*24*time.Hour),
		TLSDir:             env.String("AUTH_TLS_DIR", "secrets/tls/auth"),
		InternalAddr:       env.String("AUTH_INTERNAL_ADDR", ":9082"),
	}

	format := "text"
	if cfg.Env == "production" {
		format = "json"
	}

	cfg.LogFormat = env.OneOf("LOG_FORMAT", format, "text", "json")

	if cfg.DBMaxConns < 1 || cfg.DBMaxConns > 100 {
		env.Invalid("AUTH_DB_MAX_CONNS", "must be between 1 and 100")
	}

	if cfg.AccessTokenTTL < time.Minute || cfg.AccessTokenTTL > time.Hour {
		env.Invalid("AUTH_ACCESS_TOKEN_TTL", "must be between 1m and 1h")
	}

	if cfg.RefreshTokenTTL <= cfg.AccessTokenTTL {
		env.Invalid("AUTH_REFRESH_TOKEN_TTL", "must be longer than AUTH_ACCESS_TOKEN_TTL")
	}

	return cfg, env.Err()
}
