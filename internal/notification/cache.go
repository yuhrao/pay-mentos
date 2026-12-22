package notification

import (
	"context"
	"sync"
	"time"
	"uuid"
)

const (
	_maxCached = 10_000
)

// CachedUsers remembers addresses for a while. A transfer sends two emails,
// and an active user gets many, so most lookups never reach auth. A changed
// address is picked up within ttl.
type CachedUsers struct {
	users   Users
	ttl     time.Duration
	mu      sync.Mutex
	entries map[uuid.UUID]cachedEmail
}

type cachedEmail struct {
	email   string
	expires time.Time
}

// NewCachedUsers returns users, with every address cached for ttl.
func NewCachedUsers(users Users, ttl time.Duration) *CachedUsers {
	return &CachedUsers{
		users:   users,
		ttl:     ttl,
		entries: make(map[uuid.UUID]cachedEmail),
	}
}

func (c *CachedUsers) Email(ctx context.Context, id uuid.UUID) (string, error) {
	c.mu.Lock()
	e, ok := c.entries[id]
	if ok && time.Now().Before(e.expires) {
		email := e.email
		c.mu.Unlock()
		return email, nil
	}
	delete(c.entries, id)
	c.mu.Unlock()

	email, err := c.users.Email(ctx, id)
	if err != nil {
		return "", err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= _maxCached {
		// NOTE: this could be clear the older ones instead.
		clear(c.entries)
	}

	c.entries[id] = cachedEmail{
		email:   email,
		expires: time.Now().Add(c.ttl),
	}

	return email, nil
}
