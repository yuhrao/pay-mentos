package wallet

import (
	"context"
	"fmt"
	"uuid"

	"github.com/jackc/pgx/v5"
	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/idempotency"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type GRPCServer struct {
	walletv1.UnimplementedWalletServiceServer
	svc  *Service
	keys *idempotency.Store
}

func NewGRPCServer(svc *Service, keys *idempotency.Store) *GRPCServer {
	return &GRPCServer{svc: svc, keys: keys}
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

func toGRPCV1Money(m Money) *walletv1.Money {
	return &walletv1.Money{AmountMinor: m.Amount, Currency: m.Currency}
}

func walletPB(acc Account) *walletv1.Wallet {
	grpcWallet := &walletv1.Wallet{
		Id:         acc.ID.String(),
		Currency:   acc.Currency,
		CreateTime: timestamppb.New(acc.CreatedAt),
	}

	if acc.OwnerID != nil {
		grpcWallet.OwnerId = acc.OwnerID.String()
	}
	return grpcWallet
}

func (s *GRPCServer) CreateWallet(ctx context.Context, req *walletv1.CreateWalletRequest) (*walletv1.CreateWalletResponse, error) {
	acc, err := s.svc.CreateWallet(ctx, caller(ctx).String(), req.Currency)
	if err != nil {
		return nil, err
	}

	return &walletv1.CreateWalletResponse{Wallet: walletPB(acc)}, nil
}

func (s *GRPCServer) GetWallet(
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

	return &walletv1.GetWalletResponse{Wallet: walletPB(acc)}, nil
}

func (s *GRPCServer) GetBalance(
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
		Balance: toGRPCV1Money(Money{
			Amount:   balance.Balance,
			Currency: balance.Currency,
		}),
	}, nil
}

func (s *GRPCServer) Transfer(
	ctx context.Context, req *walletv1.TransferRequest,
) (*walletv1.TransferResponse, error) {
	key, err := transferKey(ctx, req)
	if err != nil {
		return nil, err
	}
	amount := Money{
		Amount:   req.GetAmount().GetAmountMinor(),
		Currency: req.GetAmount().GetCurrency(),
	}

	stored, err := s.keys.Run(ctx, key, func(tx pgx.Tx) (idempotency.Response, error) {
		tr, err := s.svc.AsUser(caller(ctx)).WithTx(tx).Transfer(ctx, req.GetFromWalletId(), req.GetToWalletId(), amount)
		if err != nil {
			return idempotency.Response{}, err
		}

		// The response is stored in protobuf encoding, with the gRPC status
		// code in place of the HTTP status the REST API stores.
		body, err := proto.Marshal(&walletv1.TransferResponse{
			TransactionId: tr.TransactionID.String(),
			FromWalletId:  tr.From.String(),
			ToWalletId:    tr.To.String(),
			Amount:        toGRPCV1Money(tr.Amount),
			CreateTime:    timestamppb.New(tr.CreatedAt),
		})
		return idempotency.Response{Status: int(codes.OK), Body: body}, err
	})
	if err != nil {
		return nil, err
	}

	if stored.Replayed {
		_ = grpc.SetHeader(ctx, metadata.Pairs("idempotent-replayed", "true"))
	}

	// A first answer and a replay decode from the same stored bytes.
	resp := &walletv1.TransferResponse{}
	if err := proto.Unmarshal(stored.Body, resp); err != nil {
		return nil, fmt.Errorf("decode stored response: %w", err)
	}
	return resp, nil
}

// transferKey scopes the key to the user the caller acts for, and
// fingerprints the whole request.
func transferKey(ctx context.Context, req *walletv1.TransferRequest) (idempotency.Key, error) {
	user, ok := authn.UserID(ctx)
	if !ok {
		return idempotency.Key{}, authn.ErrMissingToken
	}

	value := req.GetIdempotencyKey()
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
	fp, err := idempotency.Fingerprint("gRPC", walletv1.WalletService_Transfer_FullMethodName, body)
	if err != nil {
		return idempotency.Key{}, err
	}

	return idempotency.Key{Scope: user.String(), Value: value, Fingerprint: fp}, nil
}
