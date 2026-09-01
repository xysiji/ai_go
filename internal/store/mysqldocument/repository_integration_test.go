package mysqldocument

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"ai_go/internal/database"
	"ai_go/internal/database/mysqlmigration"
	"ai_go/internal/knowledge"
)

func TestRepositoryAgainstMySQL(t *testing.T) {
	if os.Getenv("MYSQL_INTEGRATION_TEST") != "1" {
		t.Skip("set MYSQL_INTEGRATION_TEST=1 to run the Docker MySQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	databaseConfig := database.MySQLConfig{
		Host: mysqlEnv("MYSQL_HOST", "127.0.0.1"), Port: mysqlPort(t),
		Database: mysqlEnv("MYSQL_DATABASE", "ai_go"), User: mysqlEnv("MYSQL_USER", "ai_go"),
		Password: mysqlPassword(), ConnectTimeout: 5 * time.Second,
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
	repository, _ := New(db)
	const userID uint64 = 2001
	id := fmt.Sprintf("doc_%d", time.Now().UnixNano())
	defer db.Exec("DELETE FROM knowledge_documents WHERE id = ?", id)

	document := knowledge.Document{
		UserID: userID, ID: id, OriginalFilename: "roadmap.md", StoragePath: "hash.md", Format: "markdown",
		ContentHash: fmt.Sprintf("%064d", 1), ChunkVersion: "v1", ChunkSize: 800, ChunkOverlap: 120,
		EmbeddingModel: "fake", EmbeddingDimension: 128, VectorIndexVersion: "v1",
	}
	created, err := repository.UpsertProcessing(ctx, document)
	if err != nil || created.Status != knowledge.StatusProcessing {
		t.Fatalf("UpsertProcessing() = %+v, %v", created, err)
	}
	if err := repository.MarkReady(ctx, userID, id, 3); err != nil {
		t.Fatalf("MarkReady() error = %v", err)
	}
	ready, err := repository.Get(ctx, userID, id)
	if err != nil || ready.Status != knowledge.StatusReady || ready.ChunkCount != 3 {
		t.Fatalf("Get() ready = %+v, %v", ready, err)
	}
	if err := repository.MarkFailed(ctx, userID, id, "late failure"); !errors.Is(err, knowledge.ErrStateConflict) {
		t.Fatalf("MarkFailed() after ready error = %v", err)
	}

	if _, err := repository.UpsertProcessing(ctx, document); err != nil {
		t.Fatalf("second UpsertProcessing() error = %v", err)
	}
	if err := repository.MarkFailed(ctx, userID, id, "embedding unavailable"); err != nil {
		t.Fatalf("MarkFailed() error = %v", err)
	}
	failed, _ := repository.Get(ctx, userID, id)
	if failed.Status != knowledge.StatusFailed || failed.ErrorMessage != "embedding unavailable" {
		t.Fatalf("failed document = %+v", failed)
	}
	listed, err := repository.List(ctx, userID)
	if err != nil || len(listed) == 0 {
		t.Fatalf("List() = %d, %v", len(listed), err)
	}
	if _, err := repository.Get(ctx, userID+1, id); !errors.Is(err, knowledge.ErrDocumentNotFound) {
		t.Fatalf("cross-user Get() error = %v, want ErrDocumentNotFound", err)
	}
	if err := repository.Delete(ctx, userID+1, id); !errors.Is(err, knowledge.ErrDocumentNotFound) {
		t.Fatalf("cross-user Delete() error = %v, want ErrDocumentNotFound", err)
	}
	if err := repository.Delete(ctx, userID, id); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := repository.Get(ctx, userID, id); !errors.Is(err, knowledge.ErrDocumentNotFound) {
		t.Fatalf("Get() deleted error = %v", err)
	}
}

func mysqlPassword() string {
	if value := os.Getenv("MYSQL_PASSWORD"); value != "" {
		return value
	}
	return "ai_go_dev_password"
}

func mysqlEnv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func mysqlPort(t *testing.T) int {
	t.Helper()
	port, err := strconv.Atoi(mysqlEnv("MYSQL_PORT", "3306"))
	if err != nil || port < 1 || port > 65535 {
		t.Fatalf("MYSQL_PORT is invalid: %v", err)
	}
	return port
}
