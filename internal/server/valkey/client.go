package valkey

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ivan/rmm/pkg/protocol"
	"github.com/redis/go-redis/v9"
)

type Client struct {
	rdb *redis.Client
}

func New(ctx context.Context, addr string) (*Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr: addr,
	})
	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("valkey ping (%s): %w", addr, err)
	}
	return &Client{rdb: rdb}, nil
}

func (c *Client) Close() error {
	return c.rdb.Close()
}

func presenceKey(agentID string) string {
	return "rmm:presence:" + agentID
}

func jobChunksKey(jobID string) string {
	return "rmm:job:chunks:" + jobID
}

func jobPubChannel(jobID string) string {
	return "rmm:job:pub:" + jobID
}

func telemetryLatestKey(agentID string) string {
	return "rmm:telemetry:latest:" + agentID
}

func telemetrySeriesKey(agentID string) string {
	return "rmm:telemetry:series:" + agentID
}

// MarkOnline refreshes an agent's ephemeral presence record in Valkey.
func (c *Client) MarkOnline(ctx context.Context, agentID string, ttl time.Duration) error {
	return c.rdb.Set(ctx, presenceKey(agentID), time.Now().UTC().Format(time.RFC3339), ttl).Err()
}

// MarkOffline immediately clears an agent's ephemeral presence key on disconnect.
func (c *Client) MarkOffline(ctx context.Context, agentID string) error {
	return c.rdb.Del(ctx, presenceKey(agentID)).Err()
}

// OnlineSet checks Valkey presence for a slice of agent IDs in a single MGET round-trip.
func (c *Client) OnlineSet(ctx context.Context, agentIDs []string) (map[string]bool, error) {
	out := make(map[string]bool, len(agentIDs))
	if len(agentIDs) == 0 {
		return out, nil
	}
	keys := make([]string, len(agentIDs))
	for i, id := range agentIDs {
		keys[i] = presenceKey(id)
	}
	vals, err := c.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	for i, v := range vals {
		if v != nil {
			out[agentIDs[i]] = true
		}
	}
	return out, nil
}

// SaveTelemetry caches the latest telemetry snapshot and appends it to a 60-sample rolling ring buffer in Valkey.
func (c *Client) SaveTelemetry(ctx context.Context, agentID string, sample protocol.TelemetryPayload) error {
	b, err := json.Marshal(sample)
	if err != nil {
		return err
	}
	pipe := c.rdb.Pipeline()
	pipe.Set(ctx, telemetryLatestKey(agentID), b, 15*time.Minute)
	pipe.RPush(ctx, telemetrySeriesKey(agentID), b)
	pipe.LTrim(ctx, telemetrySeriesKey(agentID), -60, -1)
	pipe.Expire(ctx, telemetrySeriesKey(agentID), 24*time.Hour)
	_, err = pipe.Exec(ctx)
	return err
}

// GetLatestTelemetryMap fetches the latest live telemetry snapshot for multiple agents in a single MGET round-trip.
func (c *Client) GetLatestTelemetryMap(ctx context.Context, agentIDs []string) (map[string]*protocol.TelemetryPayload, error) {
	out := make(map[string]*protocol.TelemetryPayload, len(agentIDs))
	if len(agentIDs) == 0 {
		return out, nil
	}
	keys := make([]string, len(agentIDs))
	for i, id := range agentIDs {
		keys[i] = telemetryLatestKey(id)
	}
	vals, err := c.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	for i, v := range vals {
		raw, ok := v.(string)
		if !ok || raw == "" {
			continue
		}
		var t protocol.TelemetryPayload
		if json.Unmarshal([]byte(raw), &t) == nil {
			out[agentIDs[i]] = &t
		}
	}
	return out, nil
}

// GetTelemetrySeries returns up to the last 60 telemetry ticks for an agent from Valkey.
func (c *Client) GetTelemetrySeries(ctx context.Context, agentID string) ([]protocol.TelemetryPayload, error) {
	items, err := c.rdb.LRange(ctx, telemetrySeriesKey(agentID), 0, -1).Result()
	if err != nil {
		return nil, err
	}
	out := make([]protocol.TelemetryPayload, 0, len(items))
	for _, raw := range items {
		var t protocol.TelemetryPayload
		if json.Unmarshal([]byte(raw), &t) == nil {
			out = append(out, t)
		}
	}
	return out, nil
}

// PublishJobChunk buffers a live stdout/stderr chunk in Valkey (1h TTL) and broadcasts it via Pub/Sub.
func (c *Client) PublishJobChunk(ctx context.Context, chunk protocol.JobOutputChunk) error {
	b, err := json.Marshal(chunk)
	if err != nil {
		return err
	}
	pipe := c.rdb.Pipeline()
	pipe.RPush(ctx, jobChunksKey(chunk.JobID), b)
	pipe.Expire(ctx, jobChunksKey(chunk.JobID), time.Hour)
	pipe.Publish(ctx, jobPubChannel(chunk.JobID), b)
	_, err = pipe.Exec(ctx)
	return err
}

// PublishJobDone notifies live SSE subscribers that the job reached a terminal state.
func (c *Client) PublishJobDone(ctx context.Context, jobID string) error {
	doneMsg := `{"done":true}`
	return c.rdb.Publish(ctx, jobPubChannel(jobID), doneMsg).Err()
}

// GetBufferedChunks fetches all buffered live chunks for a job from Valkey.
func (c *Client) GetBufferedChunks(ctx context.Context, jobID string) ([]protocol.JobOutputChunk, error) {
	items, err := c.rdb.LRange(ctx, jobChunksKey(jobID), 0, -1).Result()
	if err != nil {
		return nil, err
	}
	out := make([]protocol.JobOutputChunk, 0, len(items))
	for _, raw := range items {
		var ch protocol.JobOutputChunk
		if json.Unmarshal([]byte(raw), &ch) == nil {
			out = append(out, ch)
		}
	}
	return out, nil
}

// SubscribeJob returns a Valkey Pub/Sub subscription for live job chunks.
func (c *Client) SubscribeJob(ctx context.Context, jobID string) *redis.PubSub {
	return c.rdb.Subscribe(ctx, jobPubChannel(jobID))
}
