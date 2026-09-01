// Package mysqlstore persists conversations in MySQL through GORM.
package mysqlstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ai_go/internal/conversation"

	"gorm.io/gorm"
)

type sessionModel struct {
	ID             uint64    `gorm:"primaryKey;autoIncrement"`
	UserID         uint64    `gorm:"not null;index:idx_sessions_user_updated,priority:1"`
	Title          string    `gorm:"size:200;not null"`
	ContextVersion uint64    `gorm:"not null;default:0"`
	CreatedAt      time.Time `gorm:"type:datetime(6);not null"`
	UpdatedAt      time.Time `gorm:"type:datetime(6);not null;index;index:idx_sessions_user_updated,priority:2"`
}

func (sessionModel) TableName() string { return "sessions" }

type messageModel struct {
	ID        uint64       `gorm:"primaryKey;autoIncrement;index:idx_messages_session_created,priority:3"`
	SessionID uint64       `gorm:"not null;index:idx_messages_session_created,priority:1"`
	Role      string       `gorm:"size:16;not null"`
	Content   string       `gorm:"type:longtext;not null"`
	Status    string       `gorm:"size:16;not null"`
	Model     string       `gorm:"size:128;not null;default:''"`
	CreatedAt time.Time    `gorm:"type:datetime(6);not null;index:idx_messages_session_created,priority:2"`
	UpdatedAt time.Time    `gorm:"type:datetime(6);not null"`
	Session   sessionModel `gorm:"foreignKey:SessionID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT"`
}

func (messageModel) TableName() string { return "messages" }

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) (*Repository, error) {
	if db == nil {
		return nil, fmt.Errorf("MySQL GORM database is required")
	}
	return &Repository{db: db}, nil
}

// RecoverPendingMessages marks responses interrupted by a previous process exit.
func RecoverPendingMessages(ctx context.Context, db *gorm.DB) error {
	result := db.WithContext(ctx).
		Model(&messageModel{}).
		Where("role = ? AND status = ?", conversation.RoleAssistant, conversation.MessageStatusPending).
		Updates(map[string]any{
			"status":     conversation.MessageStatusFailed,
			"updated_at": time.Now().UTC(),
		})
	if result.Error != nil {
		return fmt.Errorf("recover pending assistant messages: %w", result.Error)
	}
	return nil
}

func (r *Repository) CreateSession(ctx context.Context, userID uint64, title string) (conversation.Session, error) {
	if userID == 0 {
		return conversation.Session{}, conversation.ErrSessionNotFound
	}
	model := sessionModel{UserID: userID, Title: title}
	if err := r.db.WithContext(ctx).Create(&model).Error; err != nil {
		return conversation.Session{}, fmt.Errorf("create session: %w", err)
	}
	return mapSession(model), nil
}

func (r *Repository) ListSessions(ctx context.Context, userID uint64) ([]conversation.Session, error) {
	var models []sessionModel
	if err := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("updated_at DESC").
		Order("id DESC").
		Find(&models).Error; err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	sessions := make([]conversation.Session, 0, len(models))
	for _, model := range models {
		sessions = append(sessions, mapSession(model))
	}
	return sessions, nil
}

func (r *Repository) GetSession(ctx context.Context, userID, sessionID uint64) (conversation.Session, error) {
	var model sessionModel
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&model, sessionID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return conversation.Session{}, conversation.ErrSessionNotFound
	}
	if err != nil {
		return conversation.Session{}, fmt.Errorf("get session: %w", err)
	}
	return mapSession(model), nil
}

func (r *Repository) ListMessages(ctx context.Context, userID, sessionID uint64) ([]conversation.Message, error) {
	var models []messageModel
	if err := r.db.WithContext(ctx).
		Where("session_id = ? AND EXISTS (SELECT 1 FROM sessions WHERE sessions.id = messages.session_id AND sessions.user_id = ?)", sessionID, userID).
		Order("created_at ASC").
		Order("id ASC").
		Find(&models).Error; err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	messages := make([]conversation.Message, 0, len(models))
	for _, model := range models {
		messages = append(messages, mapMessage(model))
	}
	return messages, nil
}

func (r *Repository) CreateTurn(
	ctx context.Context,
	userID uint64,
	sessionID uint64,
	question string,
	modelName string,
) (conversation.Message, conversation.Message, uint64, error) {
	var userModel messageModel
	var assistantModel messageModel
	var contextVersion uint64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		userModel = messageModel{
			SessionID: sessionID,
			Role:      string(conversation.RoleUser),
			Content:   question,
			Status:    string(conversation.MessageStatusCompleted),
		}
		if err := tx.Create(&userModel).Error; err != nil {
			return fmt.Errorf("create user message: %w", err)
		}

		assistantModel = messageModel{
			SessionID: sessionID,
			Role:      string(conversation.RoleAssistant),
			Status:    string(conversation.MessageStatusPending),
			Model:     modelName,
		}
		if err := tx.Create(&assistantModel).Error; err != nil {
			return fmt.Errorf("create pending assistant message: %w", err)
		}

		result := tx.Model(&sessionModel{}).
			Where("id = ? AND user_id = ?", sessionID, userID).
			Updates(map[string]any{
				"context_version": gorm.Expr("context_version + 1"),
				"updated_at":      time.Now().UTC(),
			})
		if result.Error != nil {
			return fmt.Errorf("touch session: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return conversation.ErrSessionNotFound
		}
		if err := tx.Model(&sessionModel{}).
			Where("id = ?", sessionID).
			Pluck("context_version", &contextVersion).Error; err != nil {
			return fmt.Errorf("read updated context version: %w", err)
		}
		return nil
	})
	if err != nil {
		return conversation.Message{}, conversation.Message{}, 0, fmt.Errorf("create turn: %w", err)
	}
	return mapMessage(userModel), mapMessage(assistantModel), contextVersion, nil
}

func (r *Repository) FinalizeAssistant(
	ctx context.Context,
	userID uint64,
	messageID uint64,
	content string,
	status conversation.MessageStatus,
) error {
	if status != conversation.MessageStatusCompleted &&
		status != conversation.MessageStatusFailed &&
		status != conversation.MessageStatusCancelled {
		return fmt.Errorf("invalid final assistant status %q", status)
	}

	result := r.db.WithContext(ctx).
		Model(&messageModel{}).
		Where(
			"id = ? AND role = ? AND status = ? AND EXISTS (SELECT 1 FROM sessions WHERE sessions.id = messages.session_id AND sessions.user_id = ?)",
			messageID,
			conversation.RoleAssistant,
			conversation.MessageStatusPending,
			userID,
		).
		Updates(map[string]any{
			"content": content,
			"status":  status,
		})
	if result.Error != nil {
		return fmt.Errorf("finalize assistant message: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return conversation.ErrMessageStateConflict
	}
	return nil
}

func mapSession(model sessionModel) conversation.Session {
	return conversation.Session{
		ID:             model.ID,
		UserID:         model.UserID,
		Title:          model.Title,
		ContextVersion: model.ContextVersion,
		CreatedAt:      model.CreatedAt,
		UpdatedAt:      model.UpdatedAt,
	}
}

func mapMessage(model messageModel) conversation.Message {
	return conversation.Message{
		ID:        model.ID,
		SessionID: model.SessionID,
		Role:      conversation.Role(model.Role),
		Content:   model.Content,
		Status:    conversation.MessageStatus(model.Status),
		Model:     model.Model,
		CreatedAt: model.CreatedAt,
		UpdatedAt: model.UpdatedAt,
	}
}
