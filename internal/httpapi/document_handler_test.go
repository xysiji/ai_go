package httpapi

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ai_go/internal/auth"
	"ai_go/internal/knowledge"
	"github.com/gin-gonic/gin"
)

func TestDocumentRoutesCreateListAndDelete(t *testing.T) {
	documentID := "doc_0123456789abcdef01234567"
	service := &stubDocumentService{
		created:   knowledge.Document{ID: documentID, OriginalFilename: "notes.md", Status: knowledge.StatusReady, ChunkCount: 2},
		documents: []knowledge.Document{{ID: documentID, OriginalFilename: "notes.md", Status: knowledge.StatusReady}},
	}
	router := newDocumentTestRouter(t, service, 1024)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", "notes.md")
	_, _ = part.Write([]byte("# Redis\ncache"))
	_ = writer.Close()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/documents", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), documentID) {
		t.Fatalf("create response = %d %s", response.Code, response.Body.String())
	}
	if service.userID != 7 || service.filename != "notes.md" || service.content != "# Redis\ncache" {
		t.Fatalf("ingest input = user %d, %q %q", service.userID, service.filename, service.content)
	}

	listResponse := httptest.NewRecorder()
	router.ServeHTTP(listResponse, httptest.NewRequest(http.MethodGet, "/api/v1/documents", nil))
	if listResponse.Code != http.StatusOK || !strings.Contains(listResponse.Body.String(), `"documents"`) {
		t.Fatalf("list response = %d %s", listResponse.Code, listResponse.Body.String())
	}

	deleteResponse := httptest.NewRecorder()
	router.ServeHTTP(deleteResponse, httptest.NewRequest(http.MethodDelete, "/api/v1/documents/"+documentID, nil))
	if deleteResponse.Code != http.StatusNoContent || service.deletedID != documentID {
		t.Fatalf("delete response = %d, deleted=%q", deleteResponse.Code, service.deletedID)
	}
}

func TestDocumentRoutesValidateUploadsAndErrors(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		method     string
		serviceErr error
		status     int
		code       string
	}{
		{name: "invalid id", method: http.MethodDelete, path: "/api/v1/documents/nope", status: 400, code: "INVALID_DOCUMENT_ID"},
		{name: "missing", method: http.MethodDelete, path: "/api/v1/documents/doc_0123456789abcdef01234567", serviceErr: knowledge.ErrDocumentNotFound, status: 404, code: "DOCUMENT_NOT_FOUND"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &stubDocumentService{deleteErr: test.serviceErr}
			router := newDocumentTestRouter(t, service, 16)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
			if response.Code != test.status || !strings.Contains(response.Body.String(), test.code) {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
		})
	}

	service := &stubDocumentService{ingestErr: knowledge.ErrUnsupportedFileType}
	router := newDocumentTestRouter(t, service, 16)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", "bad.pdf")
	_, _ = part.Write([]byte("pdf"))
	_ = writer.Close()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/documents", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("unsupported response = %d %s", response.Code, response.Body.String())
	}
}

type stubDocumentService struct {
	created   knowledge.Document
	documents []knowledge.Document
	ingestErr error
	deleteErr error
	filename  string
	content   string
	deletedID string
	ownerID   uint64
	userID    uint64
}

func (s *stubDocumentService) Ingest(_ context.Context, userID uint64, filename string, reader io.Reader) (knowledge.Document, error) {
	data, _ := io.ReadAll(reader)
	s.userID = userID
	s.filename, s.content = filename, string(data)
	return s.created, s.ingestErr
}

func (s *stubDocumentService) List(_ context.Context, userID uint64) ([]knowledge.Document, error) {
	s.userID = userID
	return s.documents, nil
}

func (s *stubDocumentService) Delete(_ context.Context, userID uint64, documentID string) error {
	s.userID = userID
	s.deletedID = documentID
	if s.ownerID != 0 && s.ownerID != userID {
		return knowledge.ErrDocumentNotFound
	}
	return s.deleteErr
}

func newDocumentTestRouter(t *testing.T, service DocumentService, maxBytes int64) http.Handler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler, err := NewDocumentHandler(service, logger, maxBytes)
	if err != nil {
		t.Fatalf("NewDocumentHandler() error = %v", err)
	}
	router := NewRouter(RouterConfig{ServiceName: "test", Logger: logger})
	group := router.Group("/api/v1")
	group.Use(func(c *gin.Context) {
		c.Set(authPrincipalContextKey, auth.Principal{UserID: 7, Username: "alice"})
		c.Next()
	})
	RegisterDocumentRoutes(group, handler)
	return router
}
