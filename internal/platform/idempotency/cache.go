package idempotency

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

const cacheTTL = time.Hour

type cachedResponse struct {
	Fingerprint []byte `json:"fingerprint"`
	Status      int    `json:"status"`
	Body        []byte `json:"body"`
}

func cacheKey(k Key) string {
	return fmt.Sprintf("idempotency:%s:%s", k.Scope, k.Value)
}

func (store *Store) cached(ctx context.Context, key Key) (Response, error) {
	if store.cache == nil {
		return Response{}, nil
	}
	data, err := store.cache.Get(ctx, cacheKey(key)).Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			slog.WarnContext(ctx, "idempotency cache unavailable, using postgres", "err", err)
		}
		return Response{}, nil
	}

	var cached cachedResponse
	if err := json.Unmarshal(data, &cached); err != nil {
		slog.WarnContext(ctx, "idempotency cache: bad entry", "key", cacheKey(key), "err", err)

		return Response{}, nil
	}

	if !bytes.Equal(cached.Fingerprint, key.Fingerprint) {
		return Response{}, ErrKeyReused
	}

	return Response{
		Status:   cached.Status,
		Body:     cached.Body,
		Replayed: true,
	}, nil
}

func (store *Store) remember(ctx context.Context, k Key, resp Response) {
	if store.cache == nil {
		return
	}
	data, err := json.Marshal(cachedResponse{Fingerprint: k.Fingerprint, Status: resp.Status, Body: resp.Body})
	if err == nil {
		err = store.cache.Set(ctx, cacheKey(k), data, cacheTTL).Err()
	}
	if err != nil {
		slog.WarnContext(ctx, "idempotency cache unavailable, response not cached", "err", err)
	}
}
