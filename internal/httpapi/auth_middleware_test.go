package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"ai_go/internal/auth"

	"github.com/gin-gonic/gin"
)

func TestAuthenticationRequiresValidBearerToken(t *testing.T) {
	verifier := stubTokenVerifier{tokens: map[string]auth.Principal{
		"alice-token": {UserID: 7, Username: "alice"},
	}}
	router := gin.New()
	router.Use(Authentication(verifier))
	router.GET("/protected", func(c *gin.Context) {
		principal, ok := authenticatedPrincipal(c)
		if ok {
			c.JSON(http.StatusOK, gin.H{"user_id": principal.UserID})
		}
	})

	tests := []struct {
		name   string
		header string
		status int
	}{
		{name: "missing", status: http.StatusUnauthorized},
		{name: "wrong scheme", header: "Basic alice-token", status: http.StatusUnauthorized},
		{name: "invalid", header: "Bearer invalid", status: http.StatusUnauthorized},
		{name: "valid", header: "Bearer alice-token", status: http.StatusOK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/protected", nil)
			request.Header.Set("Authorization", test.header)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
			}
		})
	}
}

type stubTokenVerifier struct{ tokens map[string]auth.Principal }

func (s stubTokenVerifier) Verify(value string) (auth.Principal, error) {
	principal, exists := s.tokens[value]
	if !exists {
		return auth.Principal{}, errors.New("invalid token")
	}
	return principal, nil
}
