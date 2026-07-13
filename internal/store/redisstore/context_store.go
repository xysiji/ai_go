// Package redisstore stores rebuildable model context snapshots in Redis.
package redisstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"ai_go/internal/contextcache"
	"ai_go/internal/llm"

	"github.com/redis/go-redis/v9"
)

const contextKeyPrefix = "chat:session:"

type ContextStore struct {
	client  *redis.Client
	ttl     time.Duration
	timeout time.Duration
}

func NewContextStore(client *redis.Client, ttl, timeout time.Duration) (*ContextStore, error) {
	if client == nil {
		return nil, fmt.Errorf("Redis client is required")
	}
	if ttl <= 0 {
		return nil, fmt.Errorf("Redis context TTL must be positive")
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("Redis operation timeout must be positive")
	}
	return &ContextStore{client: client, ttl: ttl, timeout: timeout}, nil
}

type snapshotPayload struct {
	Version  uint64           `json:"version"`
	Messages []messagePayload `json:"messages"`
}

type messagePayload struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (s *ContextStore) Load(
	ctx context.Context,
	sessionID uint64,
) (contextcache.Snapshot, bool, error) {
	operationCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	value, err := s.client.Get(operationCtx, contextKey(sessionID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return contextcache.Snapshot{}, false, nil
	}
	if err != nil {
		return contextcache.Snapshot{}, false, fmt.Errorf("load Redis context: %w", err)
	}
	var payload snapshotPayload
	if err := json.Unmarshal(value, &payload); err != nil {
		return contextcache.Snapshot{}, false, fmt.Errorf("decode Redis context: %w", err)
	}
	messages := make([]llm.Message, 0, len(payload.Messages))
	for index, message := range payload.Messages {
		role := llm.Role(message.Role)
		if role != llm.RoleUser && role != llm.RoleAssistant {
			return contextcache.Snapshot{}, false, fmt.Errorf(
				"Redis context message %d has unsupported role %q",
				index,
				message.Role,
			)
		}
		messages = append(messages, llm.Message{Role: role, Content: message.Content})
	}
	return contextcache.Snapshot{Version: payload.Version, Messages: messages}, true, nil
}

func (s *ContextStore) Save(
	ctx context.Context,
	sessionID uint64,
	snapshot contextcache.Snapshot,
) error {
	operationCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	payload := snapshotPayload{
		Version:  snapshot.Version,
		Messages: make([]messagePayload, 0, len(snapshot.Messages)),
	}
	for index, message := range snapshot.Messages {
		if message.Role != llm.RoleUser && message.Role != llm.RoleAssistant {
			return fmt.Errorf("context message %d has unsupported role %q", index, message.Role)
		}
		payload.Messages = append(payload.Messages, messagePayload{
			Role:    string(message.Role),
			Content: message.Content,
		})
	}
	value, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode Redis context: %w", err)
	}
	if err := s.client.Set(operationCtx, contextKey(sessionID), value, s.ttl).Err(); err != nil {
		return fmt.Errorf("save Redis context: %w", err)
	}
	return nil
}

func (s *ContextStore) Delete(ctx context.Context, sessionID uint64) error {
	operationCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := s.client.Del(operationCtx, contextKey(sessionID)).Err(); err != nil {
		return fmt.Errorf("delete Redis context: %w", err)
	}
	return nil
}

func contextKey(sessionID uint64) string {
	return contextKeyPrefix + "{" + strconv.FormatUint(sessionID, 10) + "}:context"
}
