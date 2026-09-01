// Package auth issues and verifies short-lived access tokens.
package auth

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalidConfig = errors.New("invalid authentication configuration")
	ErrInvalidToken  = errors.New("invalid authentication token")
)

type Principal struct {
	UserID   uint64
	Username string
}

type TokenIssuer interface {
	Issue(principal Principal) (string, time.Time, error)
}

type TokenVerifier interface {
	Verify(token string) (Principal, error)
}

type Manager struct {
	secret []byte
	issuer string
	ttl    time.Duration
	now    func() time.Time
}

type claims struct {
	Username string `json:"username"`
	jwt.RegisteredClaims
}

func NewManager(secret, issuer string, ttl time.Duration) (*Manager, error) {
	secret = strings.TrimSpace(secret)
	issuer = strings.TrimSpace(issuer)
	if len([]byte(secret)) < 32 || issuer == "" || ttl <= 0 {
		return nil, ErrInvalidConfig
	}
	return &Manager{secret: []byte(secret), issuer: issuer, ttl: ttl, now: time.Now}, nil
}

func (m *Manager) Issue(principal Principal) (string, time.Time, error) {
	if principal.UserID == 0 || strings.TrimSpace(principal.Username) == "" {
		return "", time.Time{}, ErrInvalidConfig
	}
	now := m.now().UTC()
	expiresAt := now.Add(m.ttl)
	value := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Username: principal.Username,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   strconv.FormatUint(principal.UserID, 10),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	})
	signed, err := value.SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign access token: %w", err)
	}
	return signed, expiresAt, nil
}

func (m *Manager) Verify(value string) (Principal, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return Principal{}, ErrInvalidToken
	}
	parsedClaims := new(claims)
	token, err := jwt.ParseWithClaims(
		value,
		parsedClaims,
		func(token *jwt.Token) (any, error) {
			if token.Method != jwt.SigningMethodHS256 {
				return nil, ErrInvalidToken
			}
			return m.secret, nil
		},
		jwt.WithIssuer(m.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithTimeFunc(m.now),
	)
	if err != nil || token == nil || !token.Valid {
		return Principal{}, ErrInvalidToken
	}
	userID, err := strconv.ParseUint(parsedClaims.Subject, 10, 64)
	if err != nil || userID == 0 || strings.TrimSpace(parsedClaims.Username) == "" {
		return Principal{}, ErrInvalidToken
	}
	return Principal{UserID: userID, Username: parsedClaims.Username}, nil
}

var _ TokenIssuer = (*Manager)(nil)
var _ TokenVerifier = (*Manager)(nil)
