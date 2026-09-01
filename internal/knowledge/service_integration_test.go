package knowledge_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"ai_go/internal/database"
	"ai_go/internal/database/mysqlmigration"
	"ai_go/internal/document"
	"ai_go/internal/embedding"
	"ai_go/internal/knowledge"
	"ai_go/internal/rag"
	"ai_go/internal/store/mysqldocument"
	"ai_go/internal/store/redisvector"
)

func TestDocumentIngestionAndRetrievalAgainstDocker(t *testing.T) {
	if os.Getenv("E2E_INTEGRATION_TEST") != "1" {
		t.Skip("set E2E_INTEGRATION_TEST=1 to run the Docker MySQL and Redis ingestion test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const userID uint64 = 1001

	databaseConfig := database.MySQLConfig{
		Host: envOr("MYSQL_HOST", "127.0.0.1"), Port: envPort(t, "MYSQL_PORT", 3306),
		Database: envOr("MYSQL_DATABASE", "ai_go"), User: envOr("MYSQL_USER", "ai_go"),
		Password: envOr("MYSQL_PASSWORD", "ai_go_dev_password"), ConnectTimeout: 5 * time.Second,
		MaxOpenConns: 2, MaxIdleConns: 1, ConnMaxLifetime: time.Minute,
	}
	if err := mysqlmigration.Up(ctx, databaseConfig); err != nil {
		t.Fatalf("mysqlmigration.Up() error = %v", err)
	}
	db, sqlDB, err := database.OpenMySQL(ctx, databaseConfig)
	if err != nil {
		t.Fatalf("OpenMySQL() error = %v", err)
	}
	defer sqlDB.Close()
	repository, err := mysqldocument.New(db)
	if err != nil {
		t.Fatal(err)
	}

	redisClient, err := database.NewRedis(database.RedisConfig{
		Host: envOr("REDIS_HOST", "127.0.0.1"), Port: envPort(t, "REDIS_PORT", 6379),
		Password: envOr("REDIS_PASSWORD", "ai_go_redis_dev_password"), DB: 0,
		ConnectTimeout: 3 * time.Second, PoolSize: 2,
	})
	if err != nil {
		t.Fatalf("NewRedis() error = %v", err)
	}
	defer redisClient.Close()
	namespace := "test:e2e:" + time.Now().UTC().Format("20060102150405.000000000")
	defer func() {
		keys, _ := redisClient.Keys(context.Background(), namespace+"*").Result()
		if len(keys) > 0 {
			_ = redisClient.Del(context.Background(), keys...).Err()
		}
	}()

	uploadRoot := t.TempDir()
	const maxFileBytes = int64(5 * 1024 * 1024)
	storage, err := knowledge.NewLocalFileStorage(uploadRoot, maxFileBytes)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := document.NewDefaultExtractorRegistry()
	if err != nil {
		t.Fatal(err)
	}
	loader, err := document.NewFileLoader(document.FileLoaderConfig{
		Root: uploadRoot, MaxFileBytes: maxFileBytes,
	}, registry)
	if err != nil {
		t.Fatal(err)
	}
	chunker, err := document.NewSemanticChunker(document.ChunkerConfig{
		Size: 800, Overlap: 120, MinSize: 120, Version: "v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	processor, err := document.NewProcessor(loader, chunker)
	if err != nil {
		t.Fatal(err)
	}
	embedder := buildIntegrationEmbedder(t)
	vectorStore, err := redisvector.New(redisClient, redisvector.Config{
		Namespace: namespace, IndexVersion: "v1", EmbeddingModel: embedder.ModelName(),
		Dimension: embedder.Dimension(), ChunkVersion: "v1",
		OperationTimeout: 3 * time.Second, ExactSearch: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := vectorStore.CreateIndex(ctx); err != nil {
		t.Fatalf("CreateIndex() error = %v", err)
	}
	service, err := knowledge.NewService(
		repository, storage, processor, embedder, vectorStore,
		knowledge.ServiceConfig{
			ChunkSize: 800, ChunkOverlap: 120, ChunkVersion: "v1",
			VectorIndexVersion: "v1", EmbeddingBatchSize: 32,
		},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}

	fixture := filepath.Join("..", "document", "testdata", "standard_project.md")
	created := ingestFixture(t, ctx, service, userID, fixture)
	defer func() {
		_ = vectorStore.DeleteDocument(context.Background(), userID, created.ID)
		_ = repository.Delete(context.Background(), userID, created.ID)
	}()
	if created.Status != knowledge.StatusReady || created.ChunkCount != 11 {
		t.Fatalf("created document = %+v, want ready with 11 chunks", created)
	}
	if created.OriginalFilename != "standard_project.md" {
		t.Fatalf("original filename = %q", created.OriginalFilename)
	}

	duplicate := ingestFixture(t, ctx, service, userID, fixture)
	if duplicate.ID != created.ID || duplicate.ChunkCount != created.ChunkCount || duplicate.Status != knowledge.StatusReady {
		t.Fatalf("duplicate upload was not idempotent: first=%+v second=%+v", created, duplicate)
	}

	minSimilarity := 0.20
	if embedder.ModelName() != embedding.DefaultFakeModelName {
		minSimilarity = 0.50
	}
	retriever, err := rag.NewRetriever(embedder, vectorStore, rag.RetrieverConfig{
		CandidateK: 8, TopK: 4, MinSimilarity: minSimilarity, NeighborWindow: 1, MaxSources: 8,
	})
	if err != nil {
		t.Fatal(err)
	}
	sources, err := retriever.Retrieve(ctx, userID, "为什么项目不使用 RabbitMQ？")
	if err != nil {
		t.Fatalf("Retrieve() error = %v", err)
	}
	found := false
	for _, source := range sources {
		if source.DocumentID == created.ID && source.Filename == "standard_project.md" &&
			strings.Contains(source.Content, "RabbitMQ") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("RabbitMQ evidence was not retrieved: %+v", sources)
	}

	if err := service.Delete(ctx, userID, created.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := repository.Get(ctx, userID, created.ID); !errors.Is(err, knowledge.ErrDocumentNotFound) {
		t.Fatalf("Get() after delete error = %v", err)
	}
	chunks, err := vectorStore.ListDocumentChunks(ctx, userID, created.ID)
	if err != nil || len(chunks) != 0 {
		t.Fatalf("vector chunks after delete = %+v, %v", chunks, err)
	}
}

func buildIntegrationEmbedder(t *testing.T) embedding.Embedder {
	t.Helper()
	if envOr("E2E_EMBEDDING_PROVIDER", embedding.ProviderFake) == embedding.ProviderOllama {
		embedder, err := embedding.NewOllama(embedding.OllamaConfig{
			BaseURL:   envOr("OLLAMA_BASE_URL", embedding.DefaultOllamaBaseURL),
			Model:     envOr("OLLAMA_EMBEDDING_MODEL", embedding.DefaultOllamaModel),
			Dimension: embedding.DefaultOllamaDimension,
			Client:    &http.Client{Timeout: 2 * time.Minute},
		})
		if err != nil {
			t.Fatal(err)
		}
		return embedder
	}
	embedder, err := embedding.NewFake(embedding.DefaultFakeDimension)
	if err != nil {
		t.Fatal(err)
	}
	return embedder
}

func ingestFixture(t *testing.T, ctx context.Context, service *knowledge.Service, userID uint64, fixture string) knowledge.Document {
	t.Helper()
	file, err := os.Open(fixture)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer file.Close()
	created, err := service.Ingest(ctx, userID, filepath.Base(fixture), file)
	if err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}
	return created
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envPort(t *testing.T, key string, fallback int) int {
	t.Helper()
	value, err := strconv.Atoi(envOr(key, strconv.Itoa(fallback)))
	if err != nil || value < 1 || value > 65535 {
		t.Fatalf("%s is invalid: %v", key, err)
	}
	return value
}
