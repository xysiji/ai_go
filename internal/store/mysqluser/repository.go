// Package mysqluser stores application users and password credentials.
package mysqluser

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ai_go/internal/identity"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

type userModel struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement"`
	Username     string    `gorm:"size:32;not null;uniqueIndex"`
	PasswordHash string    `gorm:"size:255;not null"`
	CreatedAt    time.Time `gorm:"type:datetime(6);not null"`
	UpdatedAt    time.Time `gorm:"type:datetime(6);not null"`
}

func (userModel) TableName() string { return "users" }

type Repository struct{ db *gorm.DB }

func New(db *gorm.DB) (*Repository, error) {
	if db == nil {
		return nil, fmt.Errorf("MySQL GORM database is required")
	}
	return &Repository{db: db}, nil
}

func (r *Repository) Create(ctx context.Context, username, passwordHash string) (identity.User, error) {
	model := userModel{Username: username, PasswordHash: passwordHash}
	if err := r.db.WithContext(ctx).Create(&model).Error; err != nil {
		var mysqlError *mysql.MySQLError
		if errors.As(err, &mysqlError) && mysqlError.Number == 1062 {
			return identity.User{}, identity.ErrUsernameTaken
		}
		return identity.User{}, fmt.Errorf("create user: %w", err)
	}
	return mapUser(model), nil
}

func (r *Repository) GetCredentialByUsername(ctx context.Context, username string) (identity.Credential, error) {
	var model userModel
	err := r.db.WithContext(ctx).Where("username = ?", username).First(&model).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return identity.Credential{}, identity.ErrUserNotFound
	}
	if err != nil {
		return identity.Credential{}, fmt.Errorf("get user credential: %w", err)
	}
	return identity.Credential{User: mapUser(model), PasswordHash: model.PasswordHash}, nil
}

func mapUser(model userModel) identity.User {
	return identity.User{
		ID: model.ID, Username: model.Username,
		CreatedAt: model.CreatedAt, UpdatedAt: model.UpdatedAt,
	}
}

var _ identity.Repository = (*Repository)(nil)
