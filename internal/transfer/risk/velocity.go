package risk

import (
	"context"
	_ "embed"
	"fmt"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"
)

//go:embed velocity.lua
var velocityLuaRawScript string

var velocityScript = redis.NewScript(velocityLuaRawScript)

type Recent struct {
	Count  int
	Amount int64
}

type Velocity struct {
	rdb                       *redis.Client
	countWindow, amountWindow time.Duration
}

func NewVelocity(rdb *redis.Client, countWindow, amountWindow time.Duration) *Velocity {
	return &Velocity{
		rdb:          rdb,
		countWindow:  countWindow,
		amountWindow: amountWindow,
	}
}

func (v *Velocity) Record(ctx context.Context, userID, id uuid.UUID, amount int64) (Recent, error) {
	key := "risk:velocity:" + userID.String()
	member := fmt.Sprintf("%s:%d", id, amount)
	res, err := velocityScript.Run(
		ctx,
		v.rdb,
		[]string{key},
		member,
		v.countWindow.Milliseconds(),
		v.amountWindow.Milliseconds()).
		Int64Slice()
	if err != nil {
		return Recent{}, fmt.Errorf("velocity of %s: %w", userID, err)
	}

	return Recent{
		Count:  int(res[0]),
		Amount: res[1],
	}, nil
}
