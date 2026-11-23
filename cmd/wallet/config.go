package main

import (
	"log/slog"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/config"
	"github.com/yuhrao/paymentos/internal/platform/logging"
)

type Config struct {
	Env               string
	HTTPAddr          string
	GRPCAddr          string
	ShutdownTimeout   time.Duration
	LogLevel          slog.Level
	LogFormat         string
	DatabaseURL       string
	DBMaxConns        int
	RedisURL          string
	PublicKeyFilePath string
}

func loadconfig(env *config.Env) (Config, error) {
	cfg := Config{
		Env:               env.OneOf("APP_ENV", "development", "development", "production"),
		HTTPAddr:          env.String("WALLET_HTTP_ADDR", ":8081"),
		GRPCAddr:          env.String("WALLET_GRPC_ADDR", ":9081"),
		ShutdownTimeout:   env.Duration("WALLET_SHUTDOWN_TIMEOUT", 10*time.Second),
		LogLevel:          config.Parse(env, "LOG_LEVEL", slog.LevelInfo, logging.ParseLevel),
		DatabaseURL:       env.Required("WALLET_DATABASE_URL"),
		DBMaxConns:        env.Int("WALLET_DB_MAX_CONNS", 10),
		RedisURL:          env.String("WALLET_REDIS_URL", "redis://localhost:6379/0"),
		PublicKeyFilePath: env.Required("WALLET_AUTH_PUB_KEY_FILE_PATH"),
	}

	format := "text"
	if cfg.Env == "production" {
		format = "json"
	}

	cfg.LogFormat = env.OneOf("LOG_FORMAT", format, "text", "json")

	if cfg.DBMaxConns < 1 || cfg.DBMaxConns > 100 {
		env.Invalid("WALLET_DB_MAX_CONNS", "must be between 1 and 100")
	}

	return cfg, env.Err()
}
