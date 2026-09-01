package auth

import (
	"errors"
	"testing"
	"time"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestManagerIssuesAndVerifiesToken(t *testing.T) {
	manager, err := NewManager(testSecret, "ai_go-test", time.Hour)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	fixed := time.Date(2026, time.August, 11, 12, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return fixed }

	token, expiresAt, err := manager.Issue(Principal{UserID: 7, Username: "alice"})
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	if expiresAt != fixed.Add(time.Hour) {
		t.Fatalf("expiresAt = %s", expiresAt)
	}
	principal, err := manager.Verify(token)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if principal.UserID != 7 || principal.Username != "alice" {
		t.Fatalf("principal = %+v", principal)
	}
}

func TestManagerRejectsInvalidAndExpiredTokens(t *testing.T) {
	manager, err := NewManager(testSecret, "ai_go-test", time.Minute)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	fixed := time.Date(2026, time.August, 11, 12, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return fixed }
	token, _, err := manager.Issue(Principal{UserID: 1, Username: "alice"})
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}

	manager.now = func() time.Time { return fixed.Add(2 * time.Minute) }
	if _, err := manager.Verify(token); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired Verify() error = %v", err)
	}
	if _, err := manager.Verify("not-a-token"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("invalid Verify() error = %v", err)
	}
}

func TestManagerValidatesConfigurationAndPrincipal(t *testing.T) {
	if _, err := NewManager("short", "issuer", time.Hour); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("short secret error = %v", err)
	}
	manager, _ := NewManager(testSecret, "issuer", time.Hour)
	if _, _, err := manager.Issue(Principal{}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty principal error = %v", err)
	}
}
