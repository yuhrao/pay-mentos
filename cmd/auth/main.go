// Command auth signs users up and in: argon2id passwords, EdDSA access // tokens and rotating refresh tokens.

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/yuhrao/paymentos/db"
	"github.com/yuhrao/paymentos/internal/auth"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/config"
	"github.com/yuhrao/paymentos/internal/platform/health"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/platform/logging"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
	"github.com/yuhrao/paymentos/internal/platform/telemetry"
)

// version is stamped at build time: go build -ldflags "-X main.version=vX.Y.Z"
var version = "dev"

func main() {
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if the service is ready: for Docker")
	migrate := flag.Bool("migrate", false, "apply the database migrations, and exit")
	flag.Parse()

	cfg, err := loadconfig(config.New(os.LookupEnv))
	if err != nil {
		fmt.Fprintln(os.Stderr, "auth:", err)
		os.Exit(2)
	}

	if *healthcheck {
		if err := health.Probe(cfg.HTTPAddr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	logger := logging.New(os.Stdout, logging.Options{
		Service: "auth",
		Version: version,
		Level:   cfg.LogLevel,
		Format:  cfg.LogFormat,
	})

	// Apply the migrations, then exit: the one-shot step before a new version
	// starts, in Compose, and in Kubernetes.
	if *migrate {
		version, err := postgres.Migrate(cfg.DatabaseURL, db.Migrations("auth"))
		if err != nil {
			logger.Error("migrate", "err", err)
			os.Exit(1)
		}
		logger.Info("database migrated", "schema_version", version)

		return
	}

	// Traces go to the collector in OTEL_EXPORTER_OTLP_ENDPOINT, if there is one.
	stopTracing, err := telemetry.Setup(context.Background(),
		telemetry.Options{Service: "auth", Version: version, Env: cfg.Env})
	if err != nil {
		logger.Error("telemetry", "err", err)
		os.Exit(1)
	}

	pool, err := postgres.NewPool(context.Background(), cfg.DatabaseURL, int32(cfg.DBMaxConns))
	if err != nil {
		logger.Error("connect to postgres", "err", err)
	}

	logger.Info("connected to postgres", "max_conns", pool.Config().MaxConns)

	key, err := auth.ReadPrivateKey(cfg.PrivateKeyFilePath)
	if err != nil {
		logger.Error("read signing key", "err", err)
		os.Exit(1)
	}
	signer := auth.NewSigner(key, cfg.AccessTokenTTL)
	logger.Info("signing key loaded", "kid", authn.KeyID(signer.PublicKey()))

	probes := health.New(logger, map[string]health.Check{"postgres": pool.Ping})

	httpServer := httpx.NewHTTPServer(cfg.HTTPAddr, logger,
		httpx.WithMiddleware(httpx.Observe()),
	)
	probes.Register(&httpServer.ServeMux)
	// For Prometheus, which scrapes it every few seconds. The gateway never routes it.
	httpServer.Handle("GET /metrics", promhttp.Handler())

	svc := auth.NewService(pool, signer, cfg.RefreshTokenTTL)
	auth.NewHandler(svc, authn.NewVerifier(signer.PublicKey())).Register(httpServer)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	defer stop()

	httpServer.Start()

	<-ctx.Done()

	logger.Info("shutting down gracefully")
	probes.Drain(cfg.DrainDelay)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	httpServer.Stop(shutdownCtx)

	logger.Info("server stopped")

	pool.Close()
	logger.Info("database pool closed")
	// Last, the spans still waiting in the batch, from everything that stopped.
	if err := stopTracing(shutdownCtx); err != nil {
		logger.Error("flush traces", "err", err)
	}
}
