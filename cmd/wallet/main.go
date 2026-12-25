// Command wallet runs the wallet service: HTTP for users, Connect RPC for the // other services, all over a double-entry ledger.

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

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/grpcreflect/v2"
	"github.com/yuhrao/paymentos/db"
	"github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	"github.com/yuhrao/paymentos/internal/fx"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/config"
	"github.com/yuhrao/paymentos/internal/platform/connectx"
	"github.com/yuhrao/paymentos/internal/platform/health"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/platform/idempotency"
	"github.com/yuhrao/paymentos/internal/platform/jobs"
	"github.com/yuhrao/paymentos/internal/platform/logging"
	"github.com/yuhrao/paymentos/internal/platform/mtls"
	"github.com/yuhrao/paymentos/internal/platform/natsx"
	"github.com/yuhrao/paymentos/internal/platform/outbox"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
	"github.com/yuhrao/paymentos/internal/platform/redis"
	"github.com/yuhrao/paymentos/internal/platform/telemetry"
	"github.com/yuhrao/paymentos/internal/wallet"
	"github.com/yuhrao/paymentos/internal/wallet/walletevents"
)

// version is stamped at build time: go build -ldflags "-X main.version=vX.Y.Z"
var version = "dev"

// protectedMux wraps route registration with the token verifier.
type protectedMux struct {
	mux      *http.ServeMux
	verifier *authn.Verifier
}

func (p protectedMux) Handle(pattern string, handler http.Handler) {
	p.mux.Handle(pattern, p.verifier.Require(handler))
}

func main() {
	healthcheck := flag.Bool("healthcheck", false, "exit 0 if the service is ready: for Docker")
	migrate := flag.Bool("migrate", false, "apply the database migrations, and exit")
	flag.Parse()

	cfg, err := loadconfig(config.New(os.LookupEnv))
	if err != nil {
		fmt.Fprintln(os.Stderr, "wallet:", err)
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
		Service: "wallet",
		Version: version,
		Level:   cfg.LogLevel,
		Format:  cfg.LogFormat,
	})

	if *migrate {
		version, err := postgres.Migrate(cfg.DatabaseURL, db.Migrations("wallet"))
		if err != nil {
			logger.Error("migrate", "err", err)
			os.Exit(1)
		}
		logger.Info("database migrated", "schema_version", version)

		return
	}

	// Traces go to the collector in OTEL_EXPORTER_OTLP_ENDPOINT, if there is one.
	stopTracing, err := telemetry.Setup(context.Background(),
		telemetry.Options{Service: "wallet", Version: version, Env: cfg.Env})
	if err != nil {
		logger.Error("telemetry", "err", err)
		os.Exit(1)
	}

	pool, err := postgres.NewPool(context.Background(), cfg.DatabaseURL, int32(cfg.DBMaxConns))
	if err != nil {
		logger.Error("connect to postgres", "err", err)
	}

	logger.Info("connected to postgres", "max_conns", pool.Config().MaxConns)
	outbox.RegisterMetrics(pool)
	postgres.RegisterMetrics("main", pool)
	// Reports get a pool of their own, a bulkhead: at the end of the month,
	// finance can't take the connections that payments need.
	reports, err := postgres.NewPool(context.Background(), cfg.DatabaseURL, int32(cfg.DBReportConns))
	if err != nil {
		logger.Error("connect to postgres", "err", err)
		os.Exit(1)
	}
	postgres.RegisterMetrics("reports", reports)
	wallet.RegisterMetrics(pool)

	rdb, err := redis.NewClient(cfg.RedisURL)
	if err != nil {
		logger.Error("connect to redis", "err", err)
		os.Exit(1)
	}
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		logger.Warn("redis unreachable, idempotency keys use postgres only", "err", err)
	} else {
		logger.Info("connected to redis")
	}

	// NATS must be there when we start: the stream has to exist.
	nc, err := natsx.Connect(cfg.NATSURL, "wallet", logger)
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
	if err := natsx.EnsureStream(context.Background(), js, walletevents.StreamConfig(cfg.NATSReplicas)); err != nil {
		logger.Error("create stream", "err", err)
		os.Exit(1)
	}
	pub, err := authn.ReadPublicKey(cfg.PublicKeyFilePath)
	if err != nil {
		logger.Error("read auth public key", "err", err)
		os.Exit(1)
	}
	verifier := authn.NewVerifier(pub)
	// Our certificate, and our CA's: for mTLS, with our other services.
	certs, err := mtls.Load(cfg.TLSDir)
	if err != nil {
		logger.Error("load certificates", "err", err)
		os.Exit(1)
	}

	rates, err := fx.DevRates(cfg.Env)
	if err != nil {
		logger.Error("fx rates", "err", err)
		os.Exit(1)
	}

	httpServer := httpx.NewHTTPServer(cfg.HTTPAddr, logger,
		httpx.WithProbes(map[string]httpx.Check{"postgres": pool.Ping}),
	)

	svc := wallet.NewService(wallet.NewStore(pool).ReportsOn(reports)).WithFX(wallet.FX{
		Rates: rates, QuoteTTL: cfg.FXQuoteTTL, FeeBps: int64(cfg.FXFeeBps),
	})
	idepotencyStore := idempotency.NewStore(pool, rdb)
	handler := wallet.NewHandler(svc, idepotencyStore)
	// Wrap each route's registration so every wallet endpoint is protected.
	// Registering a broad "/v1/" pattern around specific routes doesn't work:
	// the ServeMux prefers the more specific patterns, which then bypass the
	// verifier and see no user ID in context.
	handler.Register(protectedMux{mux: httpServer.ServeMux, verifier: verifier})

	// Reports for finance, over mTLS: only our back office's tools may fetch
	// them. On the mTLS port only, so the certificate carries the peer here.
	internal := http.NewServeMux()
	handler.RegisterInternal(internal)
	internal.HandleFunc("/", httpx.NotFound)
	httpServer.Handle("/internal/", mtls.Allow("ops")(httpx.Routes(internal)))

	// The hold service is machine-to-machine: calls carry no token, and the
	// requests name the user they act for instead. Reflection is development-only.
	noToken := []string{walletv1connect.HoldServiceName}
	if cfg.Env == "development" {
		noToken = append(noToken, grpcreflect.ReflectV1ServiceName, grpcreflect.ReflectV1AlphaServiceName)
	}
	rpcServer := connect.NewServer(
		connectx.Metrics,
		connectx.Recover(logger),
		connectx.Errors,
		// Who may call what, by their certificates: the gateway calls the
		// wallet API for its users, and only sagas may hold money.
		mtls.Authorize(map[string][]string{
			walletv1connect.WalletServiceName: {"gateway"},
			walletv1connect.HoldServiceName:   {"transfer"},
		}),
		verifier.Interceptor(noToken...),
	)
	walletRPCSrv := wallet.NewConnectServiceServer(svc, idepotencyStore)
	walletRPCSrv.Events = js
	walletv1connect.RegisterWalletServiceHandler(rpcServer, walletRPCSrv)
	walletv1connect.RegisterHoldServiceHandler(rpcServer, wallet.NewConnectHoldServiceServer(svc))
	if cfg.Env == "development" {
		grpcreflect.Register(rpcServer)
	}
	connecthttp.Mount(httpServer.ServeMux, rpcServer)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	defer stop()

	go idepotencyStore.Cleanup(ctx, time.Hour)

	relayCtx, stopRelay := context.WithCancel(context.Background())
	var relayWg sync.WaitGroup
	relayWg.Go(func() {
		outbox.NewRelay(pool, js, logger).Run(relayCtx)
	})

	// Scheduled jobs: every replica campaigns, and only the leader runs them.
	// They stop the moment we're asked to, so another replica takes over while
	// we drain.
	runner := jobs.NewRunner(pool, logger, []jobs.Job{{
		Name:  "reconcile",
		Every: cfg.ReconcileEvery,
		At:    cfg.ReconcileAt,
		Run:   wallet.ReconcileJob(wallet.NewStore(pool), logger),
	}})
	elector := jobs.NewElector(cfg.DatabaseURL, "wallet-jobs", logger)
	var leader sync.WaitGroup
	leader.Go(func() { elector.Run(ctx, runner.Run) })

	if err := httpServer.Start(); err != nil {
		logger.Error("http server", "err", err)
		os.Exit(1)
	}

	// The internal port: the routes just above, over mTLS. Only what comes
	// in through it gets past mtls.Allow, since here the peer is verified.
	internalSrv := &http.Server{
		Handler:           mtls.Identify(httpServer),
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

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	var wg sync.WaitGroup
	wg.Go(func() {
		httpServer.Stop(shutdownCtx)
		_ = internalSrv.Shutdown(shutdownCtx)
	})

	httpServer.Probes().Drain(cfg.DrainDelay)

	wg.Wait()

	logger.Info("servers stopped")

	stopRelay()
	relayWg.Wait()
	leader.Wait()
	logger.Info("outbox relay and jobs stopped")

	// Close the connections last: requests that were still finishing needed them.
	nc.Close()
	pool.Close()
	reports.Close()
	_ = rdb.Close()
	logger.Info("nats, database pool and redis client closed")
	// Last, the spans still waiting in the batch, from everything that stopped.
	if err := stopTracing(shutdownCtx); err != nil {
		logger.Error("flush traces", "err", err)
	}
}
