package redisstore

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"ai_go/internal/contextcache"
	"ai_go/internal/database"
	"ai_go/internal/llm"
)

func TestContextStoreAgainstRedis(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION_TEST") != "1" {
		t.Skip("set REDIS_INTEGRATION_TEST=1 to run the Docker Redis integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := database.NewRedis(database.RedisConfig{
		Host:           integrationRedisEnv("REDIS_HOST", "127.0.0.1"),
		Port:           integrationRedisPort(t),
		Password:       integrationRedisEnv("REDIS_PASSWORD", "ai_go_redis_dev_password"),
		DB:             0,
		ConnectTimeout: 2 * time.Second,
		PoolSize:       2,
	})
	if err != nil {
		t.Fatalf("NewRedis() error = %v", err)
	}
	defer client.Close()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("Redis Ping() error = %v", err)
	}

	store, err := NewContextStore(client, 2*time.Minute, time.Second)
	if err != nil {
		t.Fatalf("NewContextStore() error = %v", err)
	}
	sessionID := uint64(time.Now().UnixNano())
	defer store.Delete(context.Background(), sessionID)
	if err := store.Delete(ctx, sessionID); err != nil {
		t.Fatalf("initial Delete() error = %v", err)
	}
	if _, found, err := store.Load(ctx, sessionID); err != nil || found {
		t.Fatalf("initial Load() found=%v error=%v", found, err)
	}

	want := contextcache.Snapshot{
		Version: 3,
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: "什么是 Go context？"},
			{Role: llm.RoleAssistant, Content: "它负责取消和截止时间。"},
		},
	}
	if err := store.Save(ctx, sessionID, want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, found, err := store.Load(ctx, sessionID)
	if err != nil || !found {
		t.Fatalf("Load() found=%v error=%v", found, err)
	}
	if got.Version != want.Version || len(got.Messages) != len(want.Messages) {
		t.Fatalf("snapshot = %+v", got)
	}
	for index := range want.Messages {
		if got.Messages[index] != want.Messages[index] {
			t.Fatalf("message %d = %+v, want %+v", index, got.Messages[index], want.Messages[index])
		}
	}
	ttl, err := client.TTL(ctx, contextKey(sessionID)).Result()
	if err != nil || ttl <= 0 || ttl > 2*time.Minute {
		t.Fatalf("TTL = %s, error=%v", ttl, err)
	}

	if err := client.Set(ctx, contextKey(sessionID), "not-json", time.Minute).Err(); err != nil {
		t.Fatalf("write malformed snapshot: %v", err)
	}
	if _, _, err := store.Load(ctx, sessionID); err == nil {
		t.Fatal("Load() error = nil for malformed snapshot")
	}
	if err := store.Delete(ctx, sessionID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
}

func integrationRedisEnv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func integrationRedisPort(t *testing.T) int {
	t.Helper()
	port, err := strconv.Atoi(integrationRedisEnv("REDIS_PORT", "6379"))
	if err != nil || port < 1 || port > 65535 {
		t.Fatalf("REDIS_PORT is invalid: %v", err)
	}
	return port
}
