package wallet

import (
	"context"
	"fmt"
	"uuid"

	"connectrpc.com/connect/v2"
	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"
	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	"github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/idempotency"
	"github.com/yuhrao/paymentos/internal/wallet/walletevents"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ConnectServer serves the wallet API over Connect, for our other services.
// Like Handler, it only translates: protobuf in, calls to the Service,
// protobuf out. The rules live in the Service, so both APIs share them.
type ConnectServer struct {
	walletv1connect.UnimplementedWalletServiceHandler
	svc  *Service
	keys *idempotency.Store

	Events jetstream.JetStream
}

// NewConnectServiceServer returns a ConnectServer that serves svc. Transfers
// run once per idempotency key, and keys keeps those.
func NewConnectServiceServer(svc *Service, keys *idempotency.Store) *ConnectServer {
	return &ConnectServer{svc: svc, keys: keys}
}

func parseUUID(field, value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		var v apperr.ValidationError
		v.Add(field, "must be a UUID")
		return uuid.Nil(), v.Err()
	}
	return id, nil
}

func toConnectV1Money(m Money) *walletv1.Money {
	return &walletv1.Money{AmountMinor: m.Amount, Currency: m.Currency}
}

func fromConnectMoneyV1(m *walletv1.Money) Money {
	return Money{Amount: m.GetAmountMinor(), Currency: m.GetCurrency()}
}

func toConnectWallet(acc Account) *walletv1.Wallet {
	rpcWallet := &walletv1.Wallet{
		Id:         acc.ID.String(),
		Currency:   acc.Currency,
		CreateTime: timestamppb.New(acc.CreatedAt),
	}

	if acc.OwnerID != nil {
		rpcWallet.OwnerId = acc.OwnerID.String()
	}
	return rpcWallet
}

func (s *ConnectServer) CreateWallet(ctx context.Context, req *walletv1.CreateWalletRequest) (*walletv1.CreateWalletResponse, error) {
	acc, err := s.svc.CreateWallet(ctx, caller(ctx).String(), req.Currency)
	if err != nil {
		return nil, err
	}

	return &walletv1.CreateWalletResponse{Wallet: toConnectWallet(acc)}, nil
}

func (s *ConnectServer) GetWallet(
	ctx context.Context, req *walletv1.GetWalletRequest,
) (*walletv1.GetWalletResponse, error) {
	walletID, err := parseUUID("wallet_id", req.GetWalletId())
	if err != nil {
		return nil, err
	}
	acc, err := s.svc.AsUser(caller(ctx)).Wallet(ctx, walletID)
	if err != nil {
		return nil, err
	}

	return &walletv1.GetWalletResponse{Wallet: toConnectWallet(acc)}, nil
}

func (s *ConnectServer) GetBalance(
	ctx context.Context, req *walletv1.GetBalanceRequest,
) (*walletv1.GetBalanceResponse, error) {
	walletID, err := parseUUID("wallet_id", req.GetWalletId())
	if err != nil {
		return nil, err
	}
	balance, err := s.svc.AsUser(caller(ctx)).Balance(ctx, walletID)
	if err != nil {
		return nil, err
	}

	return &walletv1.GetBalanceResponse{
		WalletId: balance.AccountID.String(),
		Balance: toConnectV1Money(Money{
			Amount:   balance.Balance,
			Currency: balance.Currency,
		}),
	}, nil
}

func (s *ConnectServer) Deposit(
	ctx context.Context, req *walletv1.DepositRequest,
) (*walletv1.DepositResponse, error) {
	id, err := parseUUID("wallet_id", req.GetWalletId())
	if err != nil {
		return nil, err
	}
	amount := fromConnectMoneyV1(req.GetAmount())
	resp := &walletv1.DepositResponse{}
	err = s.once(ctx, req.GetIdempotencyKey(), req, resp, func(svc *Service) (proto.Message, error) {
		tx, err := svc.Deposit(ctx, id, amount)
		if err != nil {
			return nil, err
		}
		return &walletv1.DepositResponse{
			TransactionId: tx.ID.String(),
			WalletId:      id.String(),
			Amount:        toConnectV1Money(amount),
			CreateTime:    timestamppb.New(tx.CreatedAt),
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// Runs once per idempotency key, as the caller, and decodes the stored response
// into out: a first answer and a replay take the same path
func (s *ConnectServer) once(
	ctx context.Context,
	value string,
	req, out proto.Message,
	do func(svc *Service) (proto.Message, error),
) error {
	key, err := requestKey(ctx, value, req)
	if err != nil {
		return err
	}
	stored, err := s.keys.Run(ctx, key, func(tx pgx.Tx) (idempotency.Response, error) {
		resp, err := do(s.svc.AsUser(caller(ctx)).WithTx(tx))
		if err != nil {
			return idempotency.Response{}, err
		}
		body, err := proto.Marshal(resp)
		return idempotency.Response{Body: body}, err
	})
	if err != nil {
		return err
	}

	if stored.Replayed {
		if info, ok := connect.CallInfoForServerContext(ctx); ok {
			info.ResponseHeader().Set(idempotency.ReplayHeader, "true")
		}
	}

	if err := proto.Unmarshal(stored.Body, out); err != nil {
		return fmt.Errorf("decode stored response: %w", err)
	}

	return nil
}

func (s *ConnectServer) Transfer(
	ctx context.Context, req *walletv1.TransferRequest,
) (*walletv1.TransferResponse, error) {
	amount := fromConnectMoneyV1(req.GetAmount())
	resp := &walletv1.TransferResponse{}
	err := s.once(ctx, req.GetIdempotencyKey(), req, resp, func(svc *Service) (proto.Message, error) {
		tr, err := svc.Transfer(ctx, req.GetFromWalletId(), req.GetToWalletId(), amount)
		if err != nil {
			return nil, err
		}

		return &walletv1.TransferResponse{
			TransactionId: tr.TransactionID.String(),
			FromWalletId:  tr.From.String(),
			ToWalletId:    tr.To.String(),
			Amount:        toConnectV1Money(amount),
			CreateTime:    timestamppb.New(tr.CreatedAt),
		}, nil
	})
	if err != nil {
		return nil, err
	}

	if s.Events != nil {
		data, err := protojson.Marshal(resp)
		if err != nil {
			return nil, err
		}

		subject := walletevents.Subject(walletevents.TransferCompleted)
		if _, err := s.Events.Publish(ctx, subject, data); err != nil {
			return nil, err
		}
	}

	return resp, nil
}

func requestKey(ctx context.Context, value string, req proto.Message) (idempotency.Key, error) {
	user, ok := authn.UserID(ctx)
	if !ok {
		return idempotency.Key{}, authn.ErrMissingToken
	}
	if value == "" || len(value) > 255 {
		var v apperr.ValidationError
		v.Add("idempotency_key", "must be 1 to 255 characters")
		return idempotency.Key{}, v.Err()
	}

	// Deterministic: the same request always encodes to the same bytes.
	body, err := proto.MarshalOptions{Deterministic: true}.Marshal(req)
	if err != nil {
		return idempotency.Key{}, err
	}

	info, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return idempotency.Key{}, fmt.Errorf("wallet: missing Connect call info")
	}
	fp, err := requestFingerprint(info.Spec.Procedure, body)
	if err != nil {
		return idempotency.Key{}, err
	}

	return idempotency.Key{Scope: user.String(), Value: value, Fingerprint: fp}, nil
}

func requestFingerprint(procedure string, body []byte) ([]byte, error) {
	// Keep the legacy transport label: old persisted idempotency keys must
	// still replay after the Connect migration.
	return idempotency.Fingerprint("gRPC", procedure, body)
}
