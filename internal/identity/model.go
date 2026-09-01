// Package identity contains user registration and authentication use cases.
package identity

import (
	"context"
	"errors"
	"time"
)

var (
	ErrUserNotFound       = errors.New("user not found")
	ErrUsernameTaken      = errors.New("username is already registered")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrInvalidUsername    = errors.New("username must be 3-32 lowercase letters, digits, dots, underscores, or hyphens")
	ErrInvalidPassword    = errors.New("password must be 10-72 bytes")
)

type User struct {
	ID        uint64
	Username  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Credential struct {
	User         User
	PasswordHash string
}

type Repository interface {
	Create(ctx context.Context, username, passwordHash string) (User, error)
	GetCredentialByUsername(ctx context.Context, username string) (Credential, error)
}

type AccessToken struct {
	Value     string
	ExpiresAt time.Time
}
