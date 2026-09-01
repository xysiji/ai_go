package redisvector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"ai_go/internal/database"
	"ai_go/internal/vectorstore"
	"github.com/redis/go-redis/v9"
)

func TestStoreAgainstRedisVectorSet(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION_TEST") != "1" {
		t.Skip("set REDIS_INTEGRATION_TEST=1 to run the Docker Redis integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	const ownerID uint64 = 4001
	client, err := database.NewRedis(database.RedisConfig{
		Host: redisEnv("REDIS_HOST", "127.0.0.1"), Port: redisPort(t),
		Password: redisPassword(), DB: 0,
		ConnectTimeout: 2 * time.Second, PoolSize: 2,
	})
	if err != nil {
		t.Fatalf("NewRedis() error = %v", err)
	}
	defer client.Close()

	namespace := fmt.Sprintf("test:rag:%d", time.Now().UnixNano())
	store, err := New(client, Config{
		Namespace: namespace, IndexVersion: "v1", EmbeddingModel: "test",
		Dimension: 2, ChunkVersion: "v1", OperationTimeout: 3 * time.Second, ExactSearch: true,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer func() {
		keys, _ := client.Keys(context.Background(), namespace+"*").Result()
		if len(keys) > 0 {
			client.Del(context.Background(), keys...)
		}
	}()
	if err := store.CreateIndex(ctx); err != nil {
		t.Fatalf("CreateIndex() error = %v", err)
	}

	records := []vectorstore.Record{
		vectorRecord(ownerID, "doc-1", "chunk-a", 0, "Redis context", []float32{1, 0}),
		vectorRecord(ownerID, "doc-1", "chunk-b", 1, "MySQL history", []float32{0, 1}),
	}
	if err := store.UpsertChunks(ctx, ownerID, "doc-1", records); err != nil {
		t.Fatalf("UpsertChunks() error = %v", err)
	}
	if dimension, err := client.VDim(ctx, store.vectorKey).Result(); err != nil || dimension != 2 {
		t.Fatalf("VDim() = %d, %v", dimension, err)
	}
	results, err := store.Search(ctx, ownerID, []float32{0.95, 0.05}, 2)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(results) != 2 || results[0].Metadata.ChunkID != "chunk-a" || results[0].Score <= results[1].Score {
		t.Fatalf("Search() results = %+v", results)
	}
	if results[0].Score < 0.9 || results[1].Score > 0.2 {
		t.Fatalf("Search() did not expose conventional cosine similarity: %+v", results)
	}
	otherResults, err := store.Search(ctx, ownerID+1, []float32{0.95, 0.05}, 2)
	if err != nil || len(otherResults) != 0 {
		t.Fatalf("cross-user Search() = %+v, %v; want no results", otherResults, err)
	}
	chunks, err := store.ListDocumentChunks(ctx, ownerID, "doc-1")
	if err != nil || len(chunks) != 2 || chunks[0].ChunkID != "chunk-a" || chunks[1].ChunkID != "chunk-b" {
		t.Fatalf("ListDocumentChunks() = %+v, %v", chunks, err)
	}
	if _, err := store.Search(ctx, ownerID, []float32{1}, 1); !errors.Is(err, vectorstore.ErrInvalidVector) {
		t.Fatalf("invalid Search() error = %v", err)
	}

	replacement := []vectorstore.Record{
		vectorRecord(ownerID, "doc-1", "chunk-a", 0, "Redis cache", []float32{1, 0}),
	}
	if err := store.UpsertChunks(ctx, ownerID, "doc-1", replacement); err != nil {
		t.Fatalf("replacement UpsertChunks() error = %v", err)
	}
	if exists, _ := client.VIsMember(ctx, store.vectorKey, "chunk-b").Result(); exists {
		t.Fatal("stale chunk-b was not removed")
	}
	if err := store.DeleteDocument(ctx, ownerID, "doc-1"); err != nil {
		t.Fatalf("DeleteDocument() error = %v", err)
	}
	if exists, _ := client.VIsMember(ctx, store.vectorKey, "chunk-a").Result(); exists {
		t.Fatal("chunk-a still exists after document deletion")
	}

	legacyMetadata := vectorstore.ChunkMetadata{
		ChunkID: "legacy-chunk", DocumentID: "legacy-doc", Ordinal: 0,
		Content: "legacy", ContentHash: "hash", Filename: "legacy.md", ChunkVersion: "v1",
	}
	attributes, _ := json.Marshal(legacyMetadata)
	if err := client.VAddWithArgs(ctx, store.vectorKey, legacyMetadata.ChunkID,
		&redis.VectorFP32{Val: encodeFP32([]float32{1, 0})},
		&redis.VAddArgs{NoQuant: true, SetAttr: string(attributes)},
	).Err(); err != nil {
		t.Fatalf("insert legacy vector: %v", err)
	}
	if err := client.SAdd(ctx, store.documentPrefix+legacyMetadata.DocumentID, legacyMetadata.ChunkID).Err(); err != nil {
		t.Fatalf("associate legacy vector: %v", err)
	}
	legacyChunks, err := store.ListDocumentChunks(ctx, ownerID, legacyMetadata.DocumentID)
	if err != nil || len(legacyChunks) != 0 {
		t.Fatalf("legacy vector visible to retrieval: chunks=%+v error=%v", legacyChunks, err)
	}
	if err := store.DeleteDocument(ctx, ownerID, legacyMetadata.DocumentID); err != nil {
		t.Fatalf("DeleteDocument() legacy cleanup error = %v", err)
	}
	if exists, _ := client.VIsMember(ctx, store.vectorKey, legacyMetadata.ChunkID).Result(); exists {
		t.Fatal("legacy vector still exists after authorized cleanup")
	}
}

func vectorRecord(userID uint64, documentID, chunkID string, ordinal int, content string, vector []float32) vectorstore.Record {
	return vectorstore.Record{
		Metadata: vectorstore.ChunkMetadata{
			UserID: userID, ChunkID: chunkID, DocumentID: documentID, Ordinal: ordinal,
			Content: content, ContentHash: "hash", Source: "source.md", Filename: "source.md",
			StartRune: ordinal * 10, EndRune: ordinal*10 + 5, ChunkVersion: "v1",
		},
		Vector: vector,
	}
}

func redisPassword() string {
	if value := os.Getenv("REDIS_PASSWORD"); value != "" {
		return value
	}
	return "ai_go_redis_dev_password"
}

func redisEnv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func redisPort(t *testing.T) int {
	t.Helper()
	port, err := strconv.Atoi(redisEnv("REDIS_PORT", "6379"))
	if err != nil || port < 1 || port > 65535 {
		t.Fatalf("REDIS_PORT is invalid: %v", err)
	}
	return port
}
