// Command transfer runs transfers between wallets as sagas: it accepts
// requests, and an orchestrator walks the holds one step at a time.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc/credentials"

	"github.com/yuhrao/paymentos/db"
	"github.com/yuhrao/paymentos/internal/fx"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/config"
	"github.com/yuhrao/paymentos/internal/platform/health"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/platform/logging"
	"github.com/yuhrao/paymentos/internal/platform/mtls"
	"github.com/yuhrao/paymentos/internal/platform/natsx"
	"github.com/yuhrao/paymentos/internal/platform/outbox"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
	"github.com/yuhrao/paymentos/internal/platform/redis"
	"github.com/yuhrao/paymentos/internal/platform/telemetry"
	"github.com/yuhrao/paymentos/internal/transfer"
	"github.com/yuhrao/paymentos/internal/transfer/risk"
	"github.com/yuhrao/paymentos/internal/transfer/transferevents"
	"github.com/yuhrao/paymentos/internal/wallet/walletclient"
)

// version is stamped at build time: go build -ldflags "-X main.version=vX.Y.Z"
var version = "dev"

func main() {
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if the service is ready: for Docker")
	migrate := flag.Bool("migrate", false, "apply the database migrations, and exit")
	flag.Parse()

	cfg, err := loadconfig(config.New(os.LookupEnv))
	if err != nil {
		fmt.Fprintln(os.Stderr, "transfer:", err)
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
		Service: "transfer",
		Version: version,
		Level:   cfg.LogLevel,
		Format:  cfg.LogFormat,
	})

	// Apply the migrations, then exit: the one-shot step before a new version
	// starts, in Compose, and in Kubernetes.
	if *migrate {
		version, err := postgres.Migrate(cfg.DatabaseURL, db.Migrations("transfer"))
		if err != nil {
			logger.Error("migrate", "err", err)
			os.Exit(1)
		}
		logger.Info("database migrated", "schema_version", version)

		return
	}

	// Traces go to the collector in OTEL_EXPORTER_OTLP_ENDPOINT, if there is one.
	stopTracing, err := telemetry.Setup(context.Background(),
		telemetry.Options{Service: "transfer", Version: version, Env: cfg.Env})
	if err != nil {
		logger.Error("telemetry", "err", err)
		os.Exit(1)
	}

	pool, err := postgres.NewPool(context.Background(), cfg.DatabaseURL, int32(cfg.DBMaxConns))
	if err != nil {
		logger.Error("connect to postgres", "err", err)
		os.Exit(1)
	}
	logger.Info("connected to postgres", "max_conns", pool.Config().MaxConns)
	outbox.RegisterMetrics(pool)
	postgres.RegisterMetrics("main", pool)

	// NATS must be there when we start: the stream has to exist.
	nc, err := natsx.Connect(cfg.NATSURL, "transfer", logger)
	if err != nil {
		logger.Error("connect to nats", "err", err)
		os.Exit(1)
	}
	logger.Info("connected to nats", "url", nc.ConnectedUrl())
	js, err := jetstream.New(nc)
	if err != nil {
		logger.Error("jetstream", "err", err)
		os.Exit(1)
	}
	if err := natsx.EnsureStream(context.Background(), js, transferevents.StreamConfig(cfg.NATSReplicas)); err != nil {
		logger.Error("create stream", "err", err)
		os.Exit(1)
	}

	// The auth service's public key: enough to check access tokens, and
	// useless for making them.
	pub, err := authn.ReadPublicKey(cfg.PublicKeyFilePath)
	if err != nil {
		logger.Error("read auth public key", "err", err)
		os.Exit(1)
	}
	verifier := authn.NewVerifier(pub)
	// Our certificate, and our CA's: for mTLS with our other services.
	certs, err := mtls.Load(cfg.TLSDir)
	if err != nil {
		logger.Error("load certificates", "err", err)
		os.Exit(1)
	}

	// The wallet's gRPC API, over mTLS. Each call gets three seconds, retries included.
	wallet, err := walletclient.New(cfg.WalletAddr, credentials.NewTLS(certs.Client("wallet")), 3*time.Second)
	if err != nil {
		logger.Error("wallet client", "err", err)
		os.Exit(1)
	}

	store := transfer.NewStore(pool)
	store.ReviewTimout = cfg.ReviewTimeout

	// Redis keeps the velocity counters. Like the gateway's limiter, it's never
	// a reason to be unready: without it, transfers go to review.
	rdb, err := redis.NewClient(cfg.RedisURL)
	if err != nil {
		logger.Error("redis", "err", err)
		os.Exit(1)
	}
	rates, err := fx.DevRates(cfg.Env)
	if err != nil {
		logger.Error("fx rates", "err", err)
		os.Exit(1)
	}
	engine := risk.NewEngine(risk.Rules(cfg.Risk)...)
	velocity := risk.NewVelocity(rdb, cfg.Risk.CountWindow, cfg.Risk.AmountWindow)
	screener := transfer.NewRiskScreener(engine, velocity, wallet.HoldServiceClient, store, rates, logger)
	orchestrator := transfer.NewOrchestrator(store, transfer.NewWallet(wallet.HoldServiceClient), screener, logger)

	// The public API: every transfer route needs an access token. A new
	// transfer wakes the orchestrator up.
	handler := transfer.NewHandler(store, orchestrator.Wake)
	api := http.NewServeMux()
	handler.Register(api)
	api.HandleFunc("/", httpx.NotFound)

	probes := health.New(logger, map[string]health.Check{"postgres": pool.Ping})

	httpServer := httpx.NewHTTPServer(cfg.HTTPAddr, logger,
		httpx.WithMiddleware(httpx.Observe()),
	)
	probes.Register(httpServer.ServeMux)
	// For Prometheus, which scrapes it every few seconds. The gateway never routes it.
	httpServer.Handle("GET /metrics", promhttp.Handler())
	httpServer.Handle("/v1/", verifier.Require(api))
	// The review API, over mTLS: only our back office's tools, ops, may call it.
	internal := http.NewServeMux()
	handler.RegisterInternal(internal)
	internal.HandleFunc("/", httpx.NotFound)
	httpServer.Handle("/internal/", httpx.Chain(httpx.Routes(internal),
		// A certificate, then a token, then the reviewer role: our ops tools,
		// for someone who signed in.
		mtls.Allow("ops"), verifier.Require, authn.RequireRole("reviewer")))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The orchestrator and the relay have contexts of their own: they keep
	// working while the server drains, and stop after it, in that order.
	orchCtx, stopOrch := context.WithCancel(context.Background())
	relayCtx, stopRelay := context.WithCancel(context.Background())
	var orch, relay sync.WaitGroup
	orch.Go(func() { orchestrator.Run(orchCtx) })
	relay.Go(func() {
		outbox.NewRelay(pool, js, logger).Run(relayCtx)
	})

	if err := httpServer.Start(); err != nil {
		logger.Error("http server", "err", err)
		os.Exit(1)
	}

	// The internal port: the routes just above, over mTLS. Only what comes
	// in through it gets past mtls.Allow, since here the peer is verified.
	internalSrv := &http.Server{
		Handler:           httpServer,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		lis, err := tls.Listen("tcp", cfg.InternalAddr, certs.Server())
		if err == nil {
			err = internalSrv.Serve(lis)
		}
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("internal server failed", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	logger.Info("shutting down gracefully")
	probes.Drain(cfg.DrainDelay)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	httpServer.Stop(shutdownCtx)
	_ = internalSrv.Shutdown(shutdownCtx)
	logger.Info("server stopped")

	// Steps in flight finish, and are written down. Then the relay publishes
	// the events they wrote. Anything left over goes out on the next start.
	stopOrch()
	orch.Wait()
	stopRelay()
	relay.Wait()
	logger.Info("orchestrator and outbox relay stopped")

	// Close the connections last: requests that were still finishing needed them.
	_ = wallet.Close()
	nc.Close()
	pool.Close()
	logger.Info("wallet client, nats and database pool closed")
	// Last, the spans still waiting in the batch, from everything that stopped.
	if err := stopTracing(shutdownCtx); err != nil {
		logger.Error("flush traces", "err", err)
	}
}
