package identity

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"ai_go/internal/auth"

	"golang.org/x/crypto/bcrypt"
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$`)

// Comparing against a valid dummy hash keeps the unknown-user path close to
// the same bcrypt cost as a wrong password and avoids an obvious timing oracle.
var dummyPasswordHash = []byte("$2a$10$7EqJtq98hPqEX7fNZaFWoO5TFBspDSt9ywwBI.cWDrfkSHXN9eN6O")

type Service struct {
	repository Repository
	tokens     auth.TokenIssuer
}

func NewService(repository Repository, tokens auth.TokenIssuer) (*Service, error) {
	if repository == nil || tokens == nil {
		return nil, fmt.Errorf("identity repository and token issuer are required")
	}
	return &Service{repository: repository, tokens: tokens}, nil
}

func (s *Service) Register(ctx context.Context, username, password string) (User, AccessToken, error) {
	username, err := normalizeUsername(username)
	if err != nil {
		return User{}, AccessToken{}, err
	}
	if err := validatePassword(password); err != nil {
		return User{}, AccessToken{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, AccessToken{}, fmt.Errorf("hash password: %w", err)
	}
	user, err := s.repository.Create(ctx, username, string(hash))
	if err != nil {
		return User{}, AccessToken{}, err
	}
	token, err := s.issue(user)
	return user, token, err
}

func (s *Service) Login(ctx context.Context, username, password string) (User, AccessToken, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	credential, err := s.repository.GetCredentialByUsername(ctx, username)
	if errors.Is(err, ErrUserNotFound) {
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
		return User{}, AccessToken{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, AccessToken{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(credential.PasswordHash), []byte(password)) != nil {
		return User{}, AccessToken{}, ErrInvalidCredentials
	}
	token, err := s.issue(credential.User)
	return credential.User, token, err
}

// EnsureBootstrap creates the configured migration owner when it does not yet
// exist. Existing credentials must match and are never overwritten.
func (s *Service) EnsureBootstrap(ctx context.Context, username, password string) (User, error) {
	normalized, err := normalizeUsername(username)
	if err != nil {
		return User{}, err
	}
	credential, err := s.repository.GetCredentialByUsername(ctx, normalized)
	if err == nil {
		if bcrypt.CompareHashAndPassword([]byte(credential.PasswordHash), []byte(password)) != nil {
			return User{}, ErrInvalidCredentials
		}
		return credential.User, nil
	}
	if !errors.Is(err, ErrUserNotFound) {
		return User{}, err
	}
	user, _, err := s.Register(ctx, normalized, password)
	return user, err
}

func (s *Service) issue(user User) (AccessToken, error) {
	value, expiresAt, err := s.tokens.Issue(auth.Principal{UserID: user.ID, Username: user.Username})
	if err != nil {
		return AccessToken{}, fmt.Errorf("issue access token: %w", err)
	}
	return AccessToken{Value: value, ExpiresAt: expiresAt}, nil
}

func normalizeUsername(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if !usernamePattern.MatchString(value) {
		return "", ErrInvalidUsername
	}
	return value, nil
}

func validatePassword(value string) error {
	length := len([]byte(value))
	if length < 10 || length > 72 {
		return ErrInvalidPassword
	}
	return nil
}
