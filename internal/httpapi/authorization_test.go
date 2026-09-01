package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"ai_go/internal/auth"
)

func TestProtectedRoutesRejectCrossUserResourceAccess(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	sessionService := &stubSessionService{ownerID: 7}
	documentService := &stubDocumentService{ownerID: 7}
	sessionHandler, _ := NewSessionHandler(sessionService, logger, "fake")
	documentHandler, _ := NewDocumentHandler(documentService, logger, 1024)
	router := NewRouter(RouterConfig{ServiceName: "test", Logger: logger})
	protected := router.Group("/api/v1")
	protected.Use(Authentication(stubTokenVerifier{tokens: map[string]auth.Principal{
		"alice-token": {UserID: 7, Username: "alice"},
		"bob-token":   {UserID: 8, Username: "bob"},
	}}))
	RegisterSessionRoutes(protected, sessionHandler)
	RegisterDocumentRoutes(protected, documentHandler)

	assertStatus := func(method, path, token string, want int) {
		t.Helper()
		request := httptest.NewRequest(method, path, nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("%s %s with %s = %d %s, want %d", method, path, token, response.Code, response.Body.String(), want)
		}
	}

	assertStatus(http.MethodGet, "/api/v1/sessions/7/messages", "bob-token", http.StatusNotFound)
	assertStatus(http.MethodDelete, "/api/v1/documents/doc_0123456789abcdef01234567", "bob-token", http.StatusNotFound)
	assertStatus(http.MethodGet, "/api/v1/sessions/7/messages", "alice-token", http.StatusOK)
	assertStatus(http.MethodDelete, "/api/v1/documents/doc_0123456789abcdef01234567", "alice-token", http.StatusNoContent)

	if sessionService.userID != 7 || documentService.userID != 7 {
		t.Fatalf("owner identity was not forwarded: session=%d document=%d", sessionService.userID, documentService.userID)
	}
}
