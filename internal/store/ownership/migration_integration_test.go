package ownership_test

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
	"ai_go/internal/store/mysqluser"
	"ai_go/internal/store/ownership"
)

func TestBackfillAssignsLegacyRecordsAndRequiresAnOwner(t *testing.T) {
	if os.Getenv("MYSQL_INTEGRATION_TEST") != "1" {
		t.Skip("set MYSQL_INTEGRATION_TEST=1 to run the Docker MySQL ownership migration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	databaseConfig := database.MySQLConfig{
		Host: envOr("MYSQL_HOST", "127.0.0.1"), Port: ownershipPort(t),
		Database: envOr("MYSQL_DATABASE", "ai_go"), User: envOr("MYSQL_USER", "ai_go"),
		Password: envOr("MYSQL_PASSWORD", "ai_go_dev_password"), ConnectTimeout: 5 * time.Second,
		MaxOpenConns: 2, MaxIdleConns: 1, ConnMaxLifetime: time.Minute,
	}
	if err := mysqlmigration.Up(ctx, databaseConfig); err != nil {
		t.Fatal(err)
	}
	db, sqlDB, err := database.OpenMySQL(ctx, databaseConfig)
	if err != nil {
		t.Fatalf("OpenMySQL() error = %v", err)
	}
	defer sqlDB.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	if err := tx.Exec(
		"INSERT INTO sessions (user_id, title, context_version, created_at, updated_at) VALUES (0, ?, 0, ?, ?)",
		"legacy-session", now, now,
	).Error; err != nil {
		t.Fatalf("insert legacy session: %v", err)
	}
	documentID := fmt.Sprintf("doc_%024x", now.UnixNano())
	if err := tx.Exec(`INSERT INTO knowledge_documents
		(user_id, id, original_filename, storage_path, format, content_hash, status, error_message,
		 chunk_count, chunk_version, chunk_size, chunk_overlap, embedding_model, embedding_dimension,
		 vector_index_version, created_at, updated_at)
		VALUES (0, ?, 'legacy.md', 'legacy.md', 'markdown', ?, 'ready', '', 1, 'v1', 800, 120,
		        'fake', 128, 'v1', ?, ?)`, documentID, fmt.Sprintf("%064x", now.UnixNano()), now, now).Error; err != nil {
		t.Fatalf("insert legacy document: %v", err)
	}

	if _, err := ownership.Backfill(ctx, tx, 0); !errors.Is(err, ownership.ErrLegacyOwnerRequired) {
		t.Fatalf("Backfill() without owner error = %v, want ErrLegacyOwnerRequired", err)
	}
	userRepository, _ := mysqluser.New(tx)
	owner, err := userRepository.Create(ctx, fmt.Sprintf("migration-%d", now.UnixNano()), "unused-password-hash")
	if err != nil {
		t.Fatalf("create migration owner: %v", err)
	}
	result, err := ownership.Backfill(ctx, tx, owner.ID)
	if err != nil || result.Sessions < 1 || result.Documents < 1 {
		t.Fatalf("Backfill() = %+v, %v", result, err)
	}
	var sessionOwner uint64
	if err := tx.Table("sessions").Where("title = ?", "legacy-session").Pluck("user_id", &sessionOwner).Error; err != nil || sessionOwner != owner.ID {
		t.Fatalf("migrated session owner = %d, %v", sessionOwner, err)
	}
	var migrated struct {
		UserID       uint64
		Status       string
		ChunkCount   int
		ErrorMessage string
	}
	if err := tx.Table("knowledge_documents").Where("id = ?", documentID).Take(&migrated).Error; err != nil {
		t.Fatalf("load migrated document: %v", err)
	}
	if migrated.UserID != owner.ID || migrated.Status != "failed" || migrated.ChunkCount != 0 || migrated.ErrorMessage == "" {
		t.Fatalf("migrated document = %+v", migrated)
	}
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func ownershipPort(t *testing.T) int {
	t.Helper()
	port, err := strconv.Atoi(envOr("MYSQL_PORT", "3306"))
	if err != nil || port < 1 || port > 65535 {
		t.Fatalf("MYSQL_PORT is invalid: %v", err)
	}
	return port
}
