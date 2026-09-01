package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ai_go/internal/identity"
)

func TestAuthRoutesRegisterAndLogin(t *testing.T) {
	expiresAt := time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC)
	service := &stubIdentityService{
		user:  identity.User{ID: 7, Username: "alice"},
		token: identity.AccessToken{Value: "signed-token", ExpiresAt: expiresAt},
	}
	handler, err := NewAuthHandler(service)
	if err != nil {
		t.Fatalf("NewAuthHandler() error = %v", err)
	}
	router := NewRouter(RouterConfig{ServiceName: "test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	RegisterAuthRoutes(router, handler)

	for _, test := range []struct {
		name, path string
		status     int
	}{
		{name: "register", path: "/api/v1/auth/register", status: http.StatusCreated},
		{name: "login", path: "/api/v1/auth/login", status: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(`{"username":"Alice","password":"long-password"}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.status || !strings.Contains(response.Body.String(), `"access_token":"signed-token"`) {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
		})
	}
	if service.username != "Alice" || service.password != "long-password" || service.registerCalls != 1 || service.loginCalls != 1 {
		t.Fatalf("service input/calls = %q %q register=%d login=%d", service.username, service.password, service.registerCalls, service.loginCalls)
	}
}

func TestAuthRoutesReturnStableCredentialErrors(t *testing.T) {
	service := &stubIdentityService{loginErr: identity.ErrInvalidCredentials}
	handler, _ := NewAuthHandler(service)
	router := NewRouter(RouterConfig{ServiceName: "test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	RegisterAuthRoutes(router, handler)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"alice","password":"wrong-password"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "INVALID_CREDENTIALS") || strings.Contains(response.Body.String(), "user not found") {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
}

type stubIdentityService struct {
	user          identity.User
	token         identity.AccessToken
	registerErr   error
	loginErr      error
	username      string
	password      string
	registerCalls int
	loginCalls    int
}

func (s *stubIdentityService) Register(_ context.Context, username, password string) (identity.User, identity.AccessToken, error) {
	s.username, s.password = username, password
	s.registerCalls++
	return s.user, s.token, s.registerErr
}

func (s *stubIdentityService) Login(_ context.Context, username, password string) (identity.User, identity.AccessToken, error) {
	s.username, s.password = username, password
	s.loginCalls++
	return s.user, s.token, s.loginErr
}

var _ IdentityService = (*stubIdentityService)(nil)
