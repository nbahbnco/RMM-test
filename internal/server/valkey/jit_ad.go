package valkey

import (
	"context"
	"time"
)

func jitADPasswordKey(sessionID string) string {
	return "rmm:jit_ad:pw:" + sessionID
}

// SaveJITPassword stores an ephemeral JIT Active Directory password in Valkey ONLY (never PostgreSQL).
func (c *Client) SaveJITPassword(ctx context.Context, sessionID, password string, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = time.Hour
	}
	return c.rdb.Set(ctx, jitADPasswordKey(sessionID), password, ttl).Err()
}

// GetJITPassword retrieves an active ephemeral JIT AD password if it has not expired or been burned.
func (c *Client) GetJITPassword(ctx context.Context, sessionID string) (string, error) {
	return c.rdb.Get(ctx, jitADPasswordKey(sessionID)).Result()
}

// BurnJITPassword immediately destroys the ephemeral JIT AD password from Valkey.
func (c *Client) BurnJITPassword(ctx context.Context, sessionID string) error {
	return c.rdb.Del(ctx, jitADPasswordKey(sessionID)).Err()
}
