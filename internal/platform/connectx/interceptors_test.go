package connectx

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
)

func TestMetricsRecordsClientVisibleCode(t *testing.T) {
	const procedure = "/wallet.v1.WalletService/GetBalance"
	count := func(code string) uint64 {
		t.Helper()
		families, err := prometheus.DefaultGatherer.Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, family := range families {
			if family.GetName() != "connect_server_duration_seconds" {
				continue
			}
			for _, metric := range family.GetMetric() {
				labels := metric.GetLabel()
				if len(labels) == 2 && labels[0].GetValue() == code && labels[1].GetValue() == procedure {
					return metric.GetHistogram().GetSampleCount()
				}
			}
		}
		return 0
	}

	call := func(err error) {
		t.Helper()
		handler := Metrics(func(context.Context, connect.Spec, connect.ServerStream) error { return err })
		if got := handler(t.Context(), connect.Spec{Procedure: procedure}, nil); got != err {
			t.Fatalf("handler error = %v, want %v", got, err)
		}
	}

	invalidCode := connect.CodeInvalidArgument.String()
	okBefore, invalidBefore := count("OK"), count(invalidCode)
	call(nil)
	call(connect.NewError(connect.CodeInvalidArgument, "bad request"))
	if got := count("OK") - okBefore; got != 1 {
		t.Errorf("successful RPCs recorded = %d, want 1", got)
	}
	if got := count(invalidCode) - invalidBefore; got != 1 {
		t.Errorf("invalid RPCs recorded = %d, want 1", got)
	}
}

func TestRecover(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	handler := Recover(logger)(func(context.Context, connect.Spec, connect.ServerStream) error {
		panic("boom")
	})
	err := handler(t.Context(), connect.Spec{Procedure: "/wallet.v1.WalletService/Transfer"}, nil)
	if connect.CodeOf(err) != connect.CodeInternal {
		t.Fatalf("panic error = %v", err)
	}
	var rpcErr *connect.Error
	if !errors.As(err, &rpcErr) || rpcErr.Message() != "internal error" {
		t.Fatalf("panic error = %v", err)
	}
	for _, text := range []string{"panic recovered", "boom", "stack", "wallet.v1.WalletService/Transfer"} {
		if !strings.Contains(logs.String(), text) {
			t.Errorf("logs do not contain %q: %s", text, logs.String())
		}
	}
}

func TestPropagateRequestID(t *testing.T) {
	t.Parallel()

	ctx, _ := httpx.WithRequestID(t.Context(), "req-42")
	ctx, info := connect.NewClientContext(ctx)
	called := false
	next := func(context.Context, connect.Spec) (connect.ClientStream, error) {
		called = true
		if got := info.RequestHeader().Get(_requestIDKey); got != "req-42" {
			t.Errorf("request ID = %q, want req-42", got)
		}
		return nil, nil
	}
	if _, err := PropagateRequestID(next)(ctx, connect.Spec{}); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("next interceptor was not called")
	}
}
