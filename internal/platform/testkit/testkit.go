// Package testkit provide tooling for effective testing
package testkit

import (
	"context"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	tclog "github.com/testcontainers/testcontainers-go/log"
	"github.com/testcontainers/testcontainers-go/modules/nats"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/modules/redis"
	"github.com/yuhrao/paymentos/db"
	pg "github.com/yuhrao/paymentos/internal/platform/postgres"
)

const (
	_postgresImage = "postgres:18-alpine"
	_natsImage     = "nats:2.15.3-alpine"
	_redisImage    = "redis:8-alpine"
)

// A Kit starts containers for one test package, and keeps track of them.
// After an error, it starts nothing more, and Main reports the error
type Kit struct {
	ctx        context.Context
	containers []testcontainers.Container
	err        error
}

// Main runs a test package's tests. start starts the containers they need,
// which are removed once the tests are done. With -short, nothing starts:
// integration tests skip themselves, and the unit tests run alone.
func Main(m *testing.M, start func(*Kit)) {
	flag.Parse()
	if testing.Short() {
		os.Exit(m.Run())
	}
	if !testing.Verbose() {
		tclog.SetDefault(tclog.NewNoopLogger())
	}

	k := &Kit{ctx: context.Background()}
	start(k)
	code := 1
	if k.err != nil {
		fmt.Fprintln(os.Stderr, "testkit:", k.err)
	} else {
		code = m.Run()
	}

	for _, c := range k.containers {
		_ = testcontainers.TerminateContainer(c)
	}
	os.Exit(code)
}

func (k *Kit) keep(c testcontainers.Container, err error) bool {
	k.containers = append(k.containers, c)
	k.err = err

	return err == nil
}

// Postgres starts Postgres the way Compose does, with every service's roles
// and database, applies service's migrations as its owner, and returns the
// superuser's URL for service's database.
func (k *Kit) Postgres(service string) string {
	if k.err != nil {
		return ""
	}

	scripts, _ := filepath.Glob(filepath.Join(moduleRoot(), "deploy", "postgres", "*.sql")) // sorted
	c, err := postgres.Run(
		k.ctx,
		_postgresImage,
		postgres.WithUsername("payments"),
		postgres.WithPassword("payments"),
		postgres.WithOrderedInitScripts(scripts...),
		postgres.BasicWaitStrategies(),
	)

	if !k.keep(c, err) {
		return ""
	}

	dsn, err := c.ConnectionString(k.ctx, "sslmode=disable")
	if err != nil {
		k.err = fmt.Errorf("postgres: %w", err)
		return ""
	}
	u, _ := url.Parse(dsn)
	u.Path = "/" + service
	// The migrations speak as the owner: the role that's allowed to.
	owner := *u
	owner.User = url.UserPassword(service+"_owner", service+"_owner")
	_, k.err = pg.Migrate(owner.String(), db.Migrations(service))

	return u.String()
}

func (k *Kit) NATS() string {
	if k.err != nil {
		return ""
	}
	c, err := nats.Run(k.ctx, _natsImage)

	if !k.keep(c, err) {
		return ""
	}

	url, err := c.ConnectionString(k.ctx)
	k.err = err
	return url
}

func (k *Kit) Redis() string {
	if k.err != nil {
		return ""
	}
	c, err := redis.Run(k.ctx, _redisImage)

	if !k.keep(c, err) {
		return ""
	}
	url, err := c.ConnectionString(k.ctx)
	k.err = err

	return url
}

func moduleRoot() string {
	dir, _ := os.Getwd()
	for dir != filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}

	return dir
}
