package walletclient

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
)

// interceptor fails calls that take longer than timeout in total, and retries
// retryable errors with backoff, up to _maxAttempts attempts.
func (tokens *retryTokens) interceptor(timeout time.Duration) connect.ClientInterceptor {
	return func(next connect.ClientFunc) connect.ClientFunc {
		return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			if !retryable(spec.Procedure) {
				return &deadlineStream{ctx: ctx, cancel: cancel, open: func() (connect.ClientStream, error) {
					return next(ctx, spec)
				}}, nil
			}
			return &retryStream{
				ctx:    ctx,
				cancel: cancel,
				tokens: tokens,
				open: func() (connect.ClientStream, error) {
					return next(ctx, spec)
				},
				procedure: spec.Procedure,
			}, nil
		}
	}
}

// deadlineStream only keeps the timeout alive until the call is closed: a
// stream opened with a canceled context would abort the request.
type deadlineStream struct {
	ctx    context.Context
	cancel context.CancelFunc
	stream connect.ClientStream
	open   func() (connect.ClientStream, error)
}

func (s *deadlineStream) SendHeaders() error { return s.opened().SendHeaders() }
func (s *deadlineStream) Send(msg any) error {
	return s.opened().Send(msg)
}
func (s *deadlineStream) CloseSend() error { return s.opened().CloseSend() }
func (s *deadlineStream) Receive(msg any) error {
	return s.opened().Receive(msg)
}

func (s *deadlineStream) Close() error {
	s.cancel()
	if s.stream != nil {
		return s.stream.Close()
	}
	return nil
}

func (s *deadlineStream) opened() connect.ClientStream {
	if s.stream == nil {
		s.stream, _ = s.open()
	}
	return s.stream
}

// retryStream replays the request on a fresh stream when the server answers
// with a retryable error, and keeps the timeout alive until Close.
type retryStream struct {
	ctx       context.Context
	cancel    context.CancelFunc
	tokens    *retryTokens
	open      func() (connect.ClientStream, error)
	procedure string

	stream connect.ClientStream
	req    any
	closed bool
}

func (s *retryStream) SendHeaders() error { return s.stream0().SendHeaders() }

func (s *retryStream) Send(msg any) error {
	s.req = msg
	return s.stream0().Send(msg)
}

func (s *retryStream) CloseSend() error { return s.stream0().CloseSend() }

func (s *retryStream) Receive(msg any) error {
	err := s.stream0().Receive(msg)
	if err == nil || errors.Is(err, io.EOF) {
		s.tokens.pay()
		return err
	}
	for attempt := 1; attempt < _maxAttempts; attempt++ {
		if !retryableCode(s.procedure, err) || !s.tokens.admit() {
			return err
		}
		if err := sleep(s.ctx, attempt); err != nil {
			return s.ctxError()
		}
		if err := s.replay(); err != nil {
			return err
		}
		err = s.stream.Receive(msg)
		if err == nil || errors.Is(err, io.EOF) {
			s.tokens.pay()
			return err
		}
	}
	return err
}

func (s *retryStream) Close() error {
	s.cancel()
	if s.closed {
		return nil
	}
	s.closed = true
	return s.stream.Close()
}

// replay opens a new stream and sends the request again.
func (s *retryStream) replay() error {
	stream, err := s.open()
	if err != nil {
		return err
	}
	s.stream = stream
	if s.req != nil {
		if err := stream.Send(s.req); err != nil && !errors.Is(err, io.EOF) {
			return err
		}
	}
	return stream.CloseSend()
}

func (s *retryStream) ctxError() error {
	if errors.Is(s.ctx.Err(), context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, s.ctx.Err().Error())
	}
	return connect.NewError(connect.CodeCanceled, s.ctx.Err().Error())
}

// stream0 opens the stream on first use.
func (s *retryStream) stream0() connect.ClientStream {
	if s.stream == nil {
		s.stream, _ = s.open()
	}
	return s.stream
}

func retryable(procedure string) bool {
	_, read := _reads[procedure]
	_, write := _writes[procedure]
	return read || write
}

func retryableCode(procedure string, err error) bool {
	code := connect.CodeOf(err)
	if _, read := _reads[procedure]; read {
		return code == connect.CodeUnavailable
	}
	return code == connect.CodeUnavailable || code == connect.CodeAborted
}

func sleep(ctx context.Context, attempt int) error {
	backoff := _initialBackoff
	for range attempt - 1 {
		backoff *= _backoffFactor
	}
	if backoff > _maxBackoff {
		backoff = _maxBackoff
	}
	// Full jitter, within the budget: a burst of retries spreads out.
	delay := time.Duration(rand.Int64N(int64(backoff)) + 1)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// retryTokens is gRPC's retryThrottling, in miniature: each retry spends a
// token, each success pays a fraction of one back, and with no tokens left
// a retryable failure is returned as is. The bucket starts full.
type retryTokens struct {
	mu     sync.Mutex
	tokens float64
}

func newRetryTokens() *retryTokens {
	return &retryTokens{tokens: _maxRetryTokens}
}

func (t *retryTokens) admit() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tokens < 1 {
		return false
	}
	t.tokens--
	return true
}

func (t *retryTokens) pay() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tokens < _maxRetryTokens {
		t.tokens += _retryTokenRatio
	}
}
