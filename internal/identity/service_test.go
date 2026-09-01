package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	"ai_go/internal/auth"
)

func TestServiceRegistersAndLogsIn(t *testing.T) {
	repository := &memoryRepository{credentials: make(map[string]Credential)}
	tokens := &stubTokenIssuer{}
	service, err := NewService(repository, tokens)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	user, token, err := service.Register(context.Background(), " Alice_01 ", "strong-pass-123")
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if user.Username != "alice_01" || token.Value == "" || repository.credentials[user.Username].PasswordHash == "strong-pass-123" {
		t.Fatalf("registration = %+v / %+v", user, token)
	}
	loggedIn, _, err := service.Login(context.Background(), "ALICE_01", "strong-pass-123")
	if err != nil || loggedIn.ID != user.ID {
		t.Fatalf("Login() = %+v, %v", loggedIn, err)
	}
	if _, _, err := service.Login(context.Background(), "alice_01", "wrong-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password error = %v", err)
	}
}

func TestServiceRejectsInvalidRegistrationAndDuplicate(t *testing.T) {
	repository := &memoryRepository{credentials: make(map[string]Credential)}
	service, _ := NewService(repository, &stubTokenIssuer{})
	if _, _, err := service.Register(context.Background(), "A", "strong-pass-123"); !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("invalid username error = %v", err)
	}
	if _, _, err := service.Register(context.Background(), "alice", "short"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("invalid password error = %v", err)
	}
	if _, _, err := service.Register(context.Background(), "alice", "strong-pass-123"); err != nil {
		t.Fatalf("first Register() error = %v", err)
	}
	if _, _, err := service.Register(context.Background(), "alice", "another-pass-123"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate error = %v", err)
	}
}

func TestEnsureBootstrapIsIdempotentAndVerifiesExistingPassword(t *testing.T) {
	repository := &memoryRepository{credentials: make(map[string]Credential)}
	service, _ := NewService(repository, &stubTokenIssuer{})
	first, err := service.EnsureBootstrap(context.Background(), "legacy-owner", "legacy-password")
	if err != nil {
		t.Fatalf("first EnsureBootstrap() error = %v", err)
	}
	second, err := service.EnsureBootstrap(context.Background(), "legacy-owner", "legacy-password")
	if err != nil || second.ID != first.ID || repository.nextID != 1 {
		t.Fatalf("second EnsureBootstrap() = %+v, %v, nextID=%d", second, err, repository.nextID)
	}
	if _, err := service.EnsureBootstrap(context.Background(), "legacy-owner", "different-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("mismatched bootstrap password error = %v, want ErrInvalidCredentials", err)
	}
}

type memoryRepository struct {
	credentials map[string]Credential
	nextID      uint64
}

func (r *memoryRepository) Create(_ context.Context, username, passwordHash string) (User, error) {
	if _, exists := r.credentials[username]; exists {
		return User{}, ErrUsernameTaken
	}
	r.nextID++
	user := User{ID: r.nextID, Username: username, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	r.credentials[username] = Credential{User: user, PasswordHash: passwordHash}
	return user, nil
}

func (r *memoryRepository) GetCredentialByUsername(_ context.Context, username string) (Credential, error) {
	credential, exists := r.credentials[username]
	if !exists {
		return Credential{}, ErrUserNotFound
	}
	return credential, nil
}

type stubTokenIssuer struct{}

func (stubTokenIssuer) Issue(principal auth.Principal) (string, time.Time, error) {
	return "token-for-" + principal.Username, time.Now().Add(time.Hour), nil
}
