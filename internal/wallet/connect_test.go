package wallet_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"uuid"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"connectrpc.com/grpcreflect/v2"
	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	"github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	autht "github.com/yuhrao/paymentos/internal/auth"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/connectx"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/platform/idempotency"
	"github.com/yuhrao/paymentos/internal/platform/mtls"
	"github.com/yuhrao/paymentos/internal/platform/mtls/devca"
	"github.com/yuhrao/paymentos/internal/wallet"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// connectEnv serves the real Connect API through the same handler on plaintext
// and mTLS test listeners, the way main serves its public and internal ports.
type connectEnv struct {
	svc           *wallet.Service
	wallet        walletv1connect.WalletServiceClient
	hold          walletv1connect.HoldServiceClient
	signer        *autht.Signer
	creds         map[string]*mtls.Config
	public        *httptest.Server
	internalURL   string
	publicClient  *http.Client
	walletGateway walletv1connect.WalletServiceClient
	holdGateway   walletv1connect.HoldServiceClient
}

func newConnect(t *testing.T, environment string) connectEnv {
	t.Helper()
	pool := newPool(t)
	svc := wallet.NewService(wallet.NewStore(pool))
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	creds := rpcCerts(t, "wallet", "gateway", "transfer", "ops")

	httpServer := httpx.NewHTTPServer("", slog.New(slog.DiscardHandler))
	noToken := []string{walletv1connect.HoldServiceName}
	if environment == "development" {
		noToken = append(noToken, grpcreflect.ReflectV1ServiceName, grpcreflect.ReflectV1AlphaServiceName)
	}
	rpcServer := connect.NewServer(
		connectx.Metrics,
		connectx.Recover(slog.New(slog.DiscardHandler)),
		connectx.Errors,
		mtls.Authorize(map[string][]string{
			walletv1connect.WalletServiceName: {"gateway"},
			walletv1connect.HoldServiceName:   {"transfer"},
		}),
		authn.NewVerifier(pub).Interceptor(noToken...),
	)
	walletv1connect.RegisterWalletServiceHandler(rpcServer, wallet.NewConnectServiceServer(svc, idempotency.NewStore(pool, nil)))
	walletv1connect.RegisterHoldServiceHandler(rpcServer, wallet.NewConnectHoldServiceServer(svc))
	if environment == "development" {
		grpcreflect.Register(rpcServer)
	}
	connecthttp.Mount(httpServer.ServeMux, rpcServer)

	public := httptest.NewServer(httpServer)
	t.Cleanup(public.Close)
	// The internal port the way main serves it: a TLS listener under a plain
	// net/http server, so HTTP/2 must come from the TLS settings themselves.
	internal := &http.Server{Handler: mtls.Identify(httpServer), ReadHeaderTimeout: 5 * time.Second}
	lis, err := tls.Listen("tcp", "127.0.0.1:0", creds["wallet"].Server())
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = internal.Serve(lis) }()
	t.Cleanup(func() { _ = internal.Close() })

	env := connectEnv{
		svc:          svc,
		signer:       autht.NewSigner(key, time.Minute),
		creds:        creds,
		public:       public,
		internalURL:  "https://" + lis.Addr().String(),
		publicClient: public.Client(),
	}
	gateway := env.client("gateway")
	transfer := env.client("transfer")
	env.wallet = walletv1connect.NewWalletServiceClient(gateway)
	env.hold = walletv1connect.NewHoldServiceClient(transfer)
	env.walletGateway = walletv1connect.NewWalletServiceClient(transfer)
	env.holdGateway = walletv1connect.NewHoldServiceClient(gateway)
	return env
}

func rpcCerts(t *testing.T, names ...string) map[string]*mtls.Config {
	t.Helper()
	ca, err := devca.New(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir, creds := t.TempDir(), map[string]*mtls.Config{}
	for _, name := range names {
		if err := ca.Write(dir, name); err != nil {
			t.Fatal(err)
		}
		if creds[name], err = mtls.Load(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return creds
}

func (e connectEnv) client(peer string, options ...connecthttp.Option) *connect.Client {
	transport := &http.Transport{
		TLSClientConfig:   e.creds[peer].Client("wallet"),
		ForceAttemptHTTP2: true,
	}
	httpClient := &http.Client{Transport: otelhttp.NewTransport(transport)}
	connectClient := connect.NewClient(
		connecthttp.NewTransport(httpClient, e.internalURL, options...),
		connectx.PropagateRequestID,
	)
	return connectClient
}

// as returns a context that sends an access token for the owner of a wallet.
func (e connectEnv) as(t *testing.T, walletID uuid.UUID) context.Context {
	t.Helper()
	acc, err := e.svc.Wallet(t.Context(), walletID)
	if err != nil {
		t.Fatal(err)
	}
	return e.asUser(t, *acc.OwnerID)
}

func (e connectEnv) asUser(t *testing.T, userID uuid.UUID) context.Context {
	t.Helper()
	token, err := e.signer.Issue(userID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return authn.WithToken(t.Context(), token)
}

func TestConnectAuth(t *testing.T) {
	t.Parallel()
	env := newConnect(t, "development")
	mine, theirs := newWallet(t, env.svc, 0), newWallet(t, env.svc, 0)

	tests := []struct {
		name string
		ctx  context.Context
		code connect.Code
	}{
		{"no token", t.Context(), connect.CodeUnauthenticated},
		{"not a token", authn.WithToken(t.Context(), "hello"), connect.CodeUnauthenticated},
		{"valid token", env.as(t, mine), connect.Code(0)},
		{"someone else's wallet", env.as(t, theirs), connect.CodeNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := env.wallet.GetBalance(tt.ctx, &walletv1.GetBalanceRequest{WalletId: mine.String()})
			got := connect.Code(0)
			if err != nil {
				got = connect.CodeOf(err)
			}
			if got != tt.code {
				t.Errorf("code = %s, want %s (%v)", got, tt.code, err)
			}
		})
	}

	ctx := env.as(t, mine)
	plaintext := walletv1connect.NewWalletServiceClient(connect.NewClient(
		connecthttp.NewTransport(env.publicClient, env.public.URL),
	))
	_, err := plaintext.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: mine.String()})
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("plaintext code = %v, want permission denied (%v)", connect.CodeOf(err), err)
	}
}

func TestConnectMTLSAuthorization(t *testing.T) {
	t.Parallel()
	env := newConnect(t, "development")
	acc := newWallet(t, env.svc, 1000)
	ctx := env.as(t, acc)

	_, err := env.walletGateway.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: acc.String()})
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("transfer calling wallet = %v, want permission denied", err)
	}
	_, err = env.holdGateway.DescribeWallet(t.Context(), &walletv1.DescribeWalletRequest{WalletId: acc.String()})
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("gateway calling hold = %v, want permission denied", err)
	}
	_, err = env.hold.DescribeWallet(t.Context(), &walletv1.DescribeWalletRequest{WalletId: acc.String()})
	if err != nil {
		t.Errorf("transfer calling hold without token = %v", err)
	}

	anonymous := env.creds["gateway"].Client("wallet")
	anonymous.Certificates = nil
	anonymousClient := walletv1connect.NewWalletServiceClient(connect.NewClient(connecthttp.NewTransport(
		&http.Client{Transport: &http.Transport{TLSClientConfig: anonymous}}, env.internalURL,
	)))
	_, err = anonymousClient.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: acc.String()})
	if err == nil {
		t.Fatal("anonymous mTLS call succeeded")
	}

	otherCA := rpcCerts(t, "gateway", "wallet")["gateway"].Client("wallet")
	otherCA.RootCAs = anonymous.RootCAs
	wrongCAClient := walletv1connect.NewWalletServiceClient(connect.NewClient(connecthttp.NewTransport(
		&http.Client{Transport: &http.Transport{TLSClientConfig: otherCA}}, env.internalURL,
	)))
	_, err = wrongCAClient.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: acc.String()})
	if err == nil {
		t.Fatal("wrong-CA mTLS call succeeded")
	}
}

func TestConnectServicesAndProtocols(t *testing.T) {
	t.Parallel()
	env := newConnect(t, "development")
	owner := uuid.NewV4()
	ctx := env.asUser(t, owner)
	from, err := env.wallet.CreateWallet(ctx, &walletv1.CreateWalletRequest{Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	// A user has one wallet per currency, so the receiver is another user's.
	to, err := env.wallet.CreateWallet(env.asUser(t, uuid.NewV4()), &walletv1.CreateWalletRequest{Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.wallet.GetWallet(ctx, &walletv1.GetWalletRequest{WalletId: from.GetWallet().GetId()}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.wallet.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: from.GetWallet().GetId()}); err != nil {
		t.Fatal(err)
	}
	deposit, err := env.wallet.Deposit(ctx, &walletv1.DepositRequest{
		IdempotencyKey: uuid.NewV4().String(), WalletId: from.GetWallet().GetId(),
		Amount: &walletv1.Money{AmountMinor: 1000, Currency: "USD"},
	})
	if err != nil || deposit.GetAmount().GetAmountMinor() != 1000 {
		t.Fatalf("deposit = %v, %v", deposit, err)
	}
	if _, err := env.wallet.Transfer(ctx, &walletv1.TransferRequest{
		IdempotencyKey: uuid.NewV4().String(), FromWalletId: from.GetWallet().GetId(), ToWalletId: to.GetWallet().GetId(),
		Amount: &walletv1.Money{AmountMinor: 200, Currency: "USD"},
	}); err != nil {
		t.Fatal(err)
	}

	hold, err := env.hold.Hold(t.Context(), &walletv1.HoldRequest{
		HoldId: uuid.NewV4().String(), OwnerId: owner.String(), WalletId: from.GetWallet().GetId(),
		Amount: &walletv1.Money{AmountMinor: 100, Currency: "USD"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.hold.Capture(t.Context(), &walletv1.CaptureRequest{
		HoldId: hold.GetHold().GetId(), ToWalletId: to.GetWallet().GetId(),
	}); err != nil {
		t.Fatal(err)
	}
	hold, err = env.hold.Hold(t.Context(), &walletv1.HoldRequest{
		HoldId: uuid.NewV4().String(), OwnerId: owner.String(), WalletId: from.GetWallet().GetId(),
		Amount: &walletv1.Money{AmountMinor: 50, Currency: "USD"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.hold.Release(t.Context(), &walletv1.ReleaseRequest{HoldId: hold.GetHold().GetId()}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.hold.DescribeWallet(t.Context(), &walletv1.DescribeWalletRequest{WalletId: from.GetWallet().GetId()}); err != nil {
		t.Fatal(err)
	}

	grpcWallet := walletv1connect.NewWalletServiceClient(env.client("gateway", connecthttp.WithGRPC()))
	if _, err := grpcWallet.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: from.GetWallet().GetId()}); err != nil {
		t.Fatalf("gRPC-compatible call: %v", err)
	}

	body := []byte(`{"wallet_id":"` + from.GetWallet().GetId() + `"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		env.internalURL+walletv1connect.WalletServiceGetBalanceProcedure, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	info, ok := connect.CallInfoForClientContext(ctx)
	if !ok {
		t.Fatal("missing authorization call info")
	}
	req.Header.Set("Authorization", info.RequestHeader().Get("Authorization"))
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: env.creds["gateway"].Client("wallet")}}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !json.Valid(responseBody) {
		t.Errorf("Connect JSON response = %d %s", resp.StatusCode, responseBody)
	}

	unknownSpec := connect.Spec{
		StreamType: connect.StreamTypeUnary,
		Schema:     walletv1.File_wallet_v1_wallet_proto.Services().ByName("WalletService").Methods().ByName("GetBalance"),
		Procedure:  "/wallet.v1.WalletService/Unknown",
	}
	var unknownResp walletv1.GetBalanceResponse
	err = env.client("gateway").CallUnary(ctx, unknownSpec, &walletv1.GetBalanceRequest{WalletId: from.GetWallet().GetId()}, &unknownResp)
	if connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Errorf("unknown procedure = %v, want unimplemented", err)
	}
}

func TestConnectErrors(t *testing.T) {
	t.Parallel()
	env := newConnect(t, "development")
	alice, bob := newWallet(t, env.svc, 1000), newWallet(t, env.svc, 0)
	ctx, from, to := env.as(t, alice), alice.String(), bob.String()
	transfer := func(key string, amount int64) *walletv1.TransferRequest {
		return &walletv1.TransferRequest{
			IdempotencyKey: key, FromWalletId: from, ToWalletId: to,
			Amount: &walletv1.Money{AmountMinor: amount, Currency: "USD"},
		}
	}

	_, err := env.wallet.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: uuid.NewV4().String()})
	expect(t, "unknown wallet", err, connect.CodeNotFound, "")
	_, err = env.wallet.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: "42"})
	expect(t, "malformed ID", err, connect.CodeInvalidArgument, "wallet_id")
	_, err = env.wallet.Transfer(ctx, transfer("", 100))
	expect(t, "no idempotency key", err, connect.CodeInvalidArgument, "idempotency_key")
	_, err = env.wallet.Transfer(ctx, transfer(uuid.NewV4().String(), 5000))
	expect(t, "too much", err, connect.CodeFailedPrecondition, "insufficient_funds")

	// A retry with the same key replays the first response, and says so.
	key := uuid.NewV4().String()
	callCtx, info := connect.NewClientContext(t.Context())
	callCtx = authn.WithToken(callCtx, authToken(t, env, alice))
	first, err := env.wallet.Transfer(callCtx, transfer(key, 600))
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if got := info.ResponseHeader().Get(idempotency.ReplayHeader); got != "" {
		t.Errorf("first replay header = %q", got)
	}
	again, err := env.wallet.Transfer(callCtx, transfer(key, 600))
	if err != nil || again.GetTransactionId() != first.GetTransactionId() {
		t.Fatalf("retry = %v, %v; want transaction %s", again, err, first.GetTransactionId())
	}
	if got := info.ResponseHeader().Get(idempotency.ReplayHeader); got != "true" {
		t.Errorf("idempotent-replayed = %q, want true", got)
	}
	_, err = env.wallet.Transfer(callCtx, transfer(key, 700))
	expect(t, "key reused", err, connect.CodeFailedPrecondition, "")
}

func authToken(t *testing.T, env connectEnv, walletID uuid.UUID) string {
	t.Helper()
	acc, err := env.svc.Wallet(t.Context(), walletID)
	if err != nil {
		t.Fatal(err)
	}
	token, err := env.signer.Issue(*acc.OwnerID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestConnectRequestID(t *testing.T) {
	t.Parallel()
	env := newConnect(t, "development")
	acc := newWallet(t, env.svc, 0)

	ctx, _ := httpx.WithRequestID(t.Context(), "req-42")
	ctx, info := connect.NewClientContext(ctx)
	ctx = authn.WithToken(ctx, authToken(t, env, acc))
	_, err := env.wallet.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: acc.String()})
	if err != nil {
		t.Fatal(err)
	}
	if got := info.RequestHeader().Get("X-Request-ID"); got != "req-42" {
		t.Errorf("outgoing request ID = %q", got)
	}
	if got := info.ResponseHeader().Values("X-Request-ID"); !slices.Equal(got, []string{"req-42"}) {
		t.Errorf("response request ID = %v", got)
	}

	ctx, info = connect.NewClientContext(t.Context())
	ctx = authn.WithToken(ctx, authToken(t, env, acc))
	_, err = env.wallet.GetBalance(ctx, &walletv1.GetBalanceRequest{WalletId: acc.String()})
	if err != nil {
		t.Fatal(err)
	}
	if got := info.ResponseHeader().Get("X-Request-ID"); got == "" {
		t.Error("server did not generate a request ID")
	}
}

func TestConnectReflection(t *testing.T) {
	t.Parallel()
	env := newConnect(t, "development")
	stream := grpcreflect.NewClient(env.client("ops", connecthttp.WithGRPC())).NewStream(t.Context())
	t.Cleanup(func() { _ = stream.Close() })
	services, err := stream.ListServices()
	if err != nil {
		t.Fatal(err)
	}
	for _, service := range []protoreflect.FullName{"wallet.v1.WalletService", "wallet.v1.HoldService"} {
		if !slices.Contains(services, service) {
			t.Errorf("reflection services = %v, missing %s", services, service)
		}
	}

	production := newConnect(t, "production")
	prodCtx := production.asUser(t, uuid.NewV4())
	prodStream := grpcreflect.NewClient(production.client("ops", connecthttp.WithGRPC())).NewStream(prodCtx)
	t.Cleanup(func() { _ = prodStream.Close() })
	if _, err := prodStream.ListServices(); err == nil {
		t.Error("production reflection is available")
	}
}

// expect checks that err is a Connect error with the code, and with a detail
// that names detail: the field of a BadRequest, or the reason of an ErrorInfo.
func expect(t *testing.T, name string, err error, code connect.Code, detail string) {
	t.Helper()
	if connect.CodeOf(err) != code {
		t.Errorf("%s: code = %s, want %s (%v)", name, connect.CodeOf(err), code, err)
		return
	}
	if detail == "" {
		return
	}
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		t.Fatalf("%s: error is %T", name, err)
	}
	for _, d := range connectErr.Details() {
		msg, err := connectproto.UnmarshalErrorDetail(d)
		if err != nil {
			continue
		}
		switch d := msg.(type) {
		case *errdetails.BadRequest:
			if d.GetFieldViolations()[0].GetField() == detail {
				return
			}
		case *errdetails.ErrorInfo:
			if d.GetReason() == detail {
				return
			}
		}
	}
	t.Errorf("%s: details = %v, want %q", name, connectErr.Details(), detail)
}
