package mysqlstore_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"ai_go/internal/conversation"
	"ai_go/internal/database"
	"ai_go/internal/database/mysqlmigration"
	"ai_go/internal/store/mysqlstore"
)

func TestRepositoryAgainstMySQL(t *testing.T) {
	if os.Getenv("MYSQL_INTEGRATION_TEST") != "1" {
		t.Skip("set MYSQL_INTEGRATION_TEST=1 to run the Docker MySQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const ownerID uint64 = 3001

	databaseConfig := database.MySQLConfig{
		Host:            integrationEnv("MYSQL_HOST", "127.0.0.1"),
		Port:            integrationPort(t),
		Database:        integrationEnv("MYSQL_DATABASE", "ai_go"),
		User:            integrationEnv("MYSQL_USER", "ai_go"),
		Password:        integrationEnv("MYSQL_PASSWORD", "ai_go_dev_password"),
		ConnectTimeout:  5 * time.Second,
		MaxOpenConns:    4,
		MaxIdleConns:    2,
		ConnMaxLifetime: 5 * time.Minute,
	}
	if err := mysqlmigration.Up(ctx, databaseConfig); err != nil {
		t.Fatalf("mysqlmigration.Up() error = %v", err)
	}
	db, sqlDB, err := database.OpenMySQL(ctx, databaseConfig)
	if err != nil {
		t.Fatalf("OpenMySQL() error = %v", err)
	}
	defer sqlDB.Close()
	repository, err := mysqlstore.New(db)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	title := fmt.Sprintf("integration-%d", time.Now().UnixNano())
	session, err := repository.CreateSession(ctx, ownerID, title)
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	defer func() {
		db.Exec("DELETE FROM messages WHERE session_id = ?", session.ID)
		db.Exec("DELETE FROM sessions WHERE id = ?", session.ID)
	}()
	if session.ID == 0 || session.UserID != ownerID || session.Title != title {
		t.Fatalf("session = %+v", session)
	}

	loaded, err := repository.GetSession(ctx, ownerID, session.ID)
	if err != nil || loaded.Title != title {
		t.Fatalf("GetSession() = %+v, %v", loaded, err)
	}
	if _, err := repository.GetSession(ctx, ownerID+1, session.ID); !errors.Is(err, conversation.ErrSessionNotFound) {
		t.Fatalf("cross-user GetSession() error = %v, want ErrSessionNotFound", err)
	}
	if _, _, _, err := repository.CreateTurn(ctx, ownerID+1, session.ID, "forbidden", "fake"); !errors.Is(err, conversation.ErrSessionNotFound) {
		t.Fatalf("cross-user CreateTurn() error = %v, want ErrSessionNotFound", err)
	}
	if _, err := repository.GetSession(ctx, ownerID, ^uint64(0)); !errors.Is(err, conversation.ErrSessionNotFound) {
		t.Fatalf("GetSession(missing) error = %v", err)
	}

	question := "你好，解释 **Go context**。"
	userMessage, assistantMessage, contextVersion, err := repository.CreateTurn(ctx, ownerID, session.ID, question, "fake")
	if err != nil {
		t.Fatalf("CreateTurn() error = %v", err)
	}
	if userMessage.Status != conversation.MessageStatusCompleted ||
		assistantMessage.Status != conversation.MessageStatusPending {
		t.Fatalf("turn = %+v / %+v", userMessage, assistantMessage)
	}
	if contextVersion != 1 {
		t.Fatalf("context version = %d, want 1", contextVersion)
	}
	answer := "Context 用于传递取消和截止时间。"
	if err := repository.FinalizeAssistant(
		ctx, ownerID,

		assistantMessage.ID,
		answer,
		conversation.MessageStatusCompleted); err != nil {
		t.Fatalf("FinalizeAssistant() error = %v", err)
	}
	if err := repository.FinalizeAssistant(
		ctx, ownerID,

		assistantMessage.ID,
		"again",
		conversation.MessageStatusCompleted); !errors.Is(err, conversation.ErrMessageStateConflict) {
		t.Fatalf("second FinalizeAssistant() error = %v", err)
	}

	messages, err := repository.ListMessages(ctx, ownerID, session.ID)
	if err != nil {
		t.Fatalf("ListMessages() error = %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("message count = %d, want 2", len(messages))
	}
	if messages[0].Role != conversation.RoleUser || messages[0].Content != question {
		t.Fatalf("user message = %+v", messages[0])
	}
	if messages[1].Role != conversation.RoleAssistant ||
		messages[1].Status != conversation.MessageStatusCompleted ||
		messages[1].Content != answer {
		t.Fatalf("assistant message = %+v", messages[1])
	}

	_, interruptedAssistant, _, err := repository.CreateTurn(ctx, ownerID, session.ID, "会被重启中断的问题", "fake")
	if err != nil {
		t.Fatalf("CreateTurn(interrupted) error = %v", err)
	}
	if err := mysqlstore.RecoverPendingMessages(ctx, db); err != nil {
		t.Fatalf("RecoverPendingMessages() error = %v", err)
	}
	messages, err = repository.ListMessages(ctx, ownerID, session.ID)
	if err != nil {
		t.Fatalf("ListMessages(after recovery) error = %v", err)
	}
	if len(messages) != 4 ||
		messages[3].ID != interruptedAssistant.ID ||
		messages[3].Status != conversation.MessageStatusFailed {
		t.Fatalf("recovered assistant message = %+v", messages)
	}

	sessions, err := repository.ListSessions(ctx, ownerID)
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	found := false
	for _, item := range sessions {
		if item.ID == session.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("created session %d not found in list", session.ID)
	}
}

func integrationEnv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func integrationPort(t *testing.T) int {
	t.Helper()
	value := integrationEnv("MYSQL_PORT", "3306")
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		t.Fatalf("MYSQL_PORT = %q, want a valid port", value)
	}
	return port
}
