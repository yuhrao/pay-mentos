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
	ShutdownTimeout   time.Duration
	DrainDelay        time.Duration // how long readiness fails before we stop
	LogLevel          slog.Level
	LogFormat         string
	DatabaseURL       string
	DBMaxConns        int
	WalletAddr        string // the wallet's gRPC API
	PublicKeyFilePath string
	NATSURL           string
	NATSReplicas      int
}

func loadconfig(env *config.Env) (Config, error) {
	cfg := Config{
		Env:               env.OneOf("APP_ENV", "development", "development", "production"),
		HTTPAddr:          env.String("TRANSFER_HTTP_ADDR", ":8083"),
		ShutdownTimeout:   env.Duration("TRANSFER_SHUTDOWN_TIMEOUT", 10*time.Second),
		DrainDelay:        env.Duration("TRANSFER_DRAIN_DELAY", 0),
		LogLevel:          config.Parse(env, "LOG_LEVEL", slog.LevelInfo, logging.ParseLevel),
		DatabaseURL:       env.Required("TRANSFER_DATABASE_URL"),
		DBMaxConns:        env.Int("TRANSFER_DB_MAX_CONNS", 10),
		WalletAddr:        env.String("TRANSFER_WALLET_ADDR", "dns:///localhost:9081"),
		PublicKeyFilePath: env.Required("TRANSFER_AUTH_PUB_KEY_FILE_PATH"),
		NATSURL:           env.String("TRANSFER_NATS_URL", "nats://localhost:4222"),
		NATSReplicas:      env.Int("TRANSFER_NATS_REPLICAS", 1),
	}

	format := "text"
	if cfg.Env == "production" {
		format = "json"
	}
	cfg.LogFormat = env.OneOf("LOG_FORMAT", format, "text", "json")

	if cfg.DBMaxConns < 1 || cfg.DBMaxConns > 100 {
		env.Invalid("TRANSFER_DB_MAX_CONNS", "must be between 1 and 100")
	}
	if cfg.NATSReplicas < 1 || cfg.NATSReplicas > 5 {
		env.Invalid("TRANSFER_NATS_REPLICAS", "must be between 1 and 5")
	}

	return cfg, env.Err()
}
