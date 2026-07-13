// Package conversation contains the session and message use cases.
package conversation

import (
	"context"
	"errors"
	"time"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type MessageStatus string

const (
	MessageStatusPending   MessageStatus = "pending"
	MessageStatusCompleted MessageStatus = "completed"
	MessageStatusFailed    MessageStatus = "failed"
	MessageStatusCancelled MessageStatus = "cancelled"
)

var (
	ErrSessionNotFound      = errors.New("session not found")
	ErrSessionBusy          = errors.New("session is already generating a response")
	ErrMessageStateConflict = errors.New("message state has changed")
)

type Session struct {
	ID             uint64
	Title          string
	ContextVersion uint64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type Message struct {
	ID        uint64
	SessionID uint64
	Role      Role
	Content   string
	Status    MessageStatus
	Model     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Repository interface {
	CreateSession(ctx context.Context, title string) (Session, error)
	ListSessions(ctx context.Context) ([]Session, error)
	GetSession(ctx context.Context, sessionID uint64) (Session, error)
	ListMessages(ctx context.Context, sessionID uint64) ([]Message, error)
	CreateTurn(ctx context.Context, sessionID uint64, question, model string) (Message, Message, uint64, error)
	FinalizeAssistant(
		ctx context.Context,
		messageID uint64,
		content string,
		status MessageStatus,
	) error
}
