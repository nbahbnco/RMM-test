package valkey

import (
	"context"
	"time"
)

func ephemeralSecretKey(namespace, id string) string {
	return "rmm:secret:" + namespace + ":" + id
}

// SaveEphemeralSecret stores a short-lived secret (e.g., reset password or live BitLocker recovery key) in Valkey ONLY.
func (c *Client) SaveEphemeralSecret(ctx context.Context, namespace, id, secret string, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return c.rdb.Set(ctx, ephemeralSecretKey(namespace, id), secret, ttl).Err()
}

// GetEphemeralSecret retrieves a short-lived secret from Valkey.
func (c *Client) GetEphemeralSecret(ctx context.Context, namespace, id string) (string, error) {
	return c.rdb.Get(ctx, ephemeralSecretKey(namespace, id)).Result()
}

// BurnEphemeralSecret immediately deletes a short-lived secret from Valkey.
func (c *Client) BurnEphemeralSecret(ctx context.Context, namespace, id string) error {
	return c.rdb.Del(ctx, ephemeralSecretKey(namespace, id)).Err()
}
