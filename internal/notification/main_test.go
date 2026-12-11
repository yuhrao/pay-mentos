package notification_test

import (
	"testing"

	"github.com/yuhrao/paymentos/internal/platform/testkit"
)

var (
	postgresURL string
	natsURL     string
)

func TestMain(m *testing.M) {
	testkit.Main(m, func(k *testkit.Kit) {
		postgresURL = k.Postgres("notification")
		natsURL = k.NATS()
	})
}
