// Command auth signs users up and in: argon2id passwords, EdDSA access // tokens and rotating refresh tokens.

package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/yuhrao/paymentos/internal/auth"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/config"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/platform/logging"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
	"github.com/yuhrao/paymentos/internal/platform/telemetry"
)

// version is stamped at build time: go build -ldflags "-X main.version=vX.Y.Z"
var version = "dev"

func main() {
	cfg, err := loadconfig(config.New(os.LookupEnv))
	if err != nil {
		fmt.Fprintln(os.Stderr, "auth:", err)
		os.Exit(2)
	}

	logger := logging.New(os.Stdout, logging.Options{
		Service: "auth",
		Version: version,
		Level:   cfg.LogLevel,
		Format:  cfg.LogFormat,
	})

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

	readyzEndpoint := func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")

		if err := pool.Ping(ctx); err != nil {
			logger.WarnContext(r.Context(), "not ready: database unreachable", "err", err)
			httpx.WriteJSON(w, r, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}

		httpx.WriteJSON(w, r, http.StatusOK, map[string]string{"status": "ready"})
	}

	httpServer := httpx.NewHTTPServer(cfg.HTTPAddr, logger,
		httpx.WithMiddleware(httpx.Observe()),
		httpx.WithDefaultHealtzEndpoint(),
		httpx.WithReadyzEndpoint(readyzEndpoint),
	)
	// For Prometheus, which scrapes it every few seconds. The gateway never routes it.
	httpServer.Handle("GET /metrics", promhttp.Handler())

	svc := auth.NewService(pool, signer, cfg.RefreshTokenTTL)
	auth.NewHandler(svc, authn.NewVerifier(signer.PublicKey())).Register(httpServer)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	defer stop()

	httpServer.Start()

	<-ctx.Done()

	logger.Info("shutting down gracefully")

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
