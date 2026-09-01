package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ai_go/internal/auth"
	"ai_go/internal/conversation"
	"ai_go/internal/grounding"
	"ai_go/internal/llm"
	"github.com/gin-gonic/gin"
)

func TestSessionRoutesCreateListAndReadMessages(t *testing.T) {
	now := time.Date(2026, 7, 13, 1, 2, 3, 0, time.UTC)
	service := &stubSessionService{
		created:  conversation.Session{ID: 7, Title: "Go", CreatedAt: now, UpdatedAt: now},
		sessions: []conversation.Session{{ID: 7, Title: "Go", CreatedAt: now, UpdatedAt: now}},
		messages: []conversation.Message{{
			ID: 9, SessionID: 7, Role: conversation.RoleUser,
			Content: "你好", Status: conversation.MessageStatusCompleted, CreatedAt: now, UpdatedAt: now,
		}},
	}
	router := newSessionTestRouter(t, service)

	create := httptest.NewRequest(http.MethodPost, "/api/v1/sessions", strings.NewReader(`{"title":"Go"}`))
	create.Header.Set("Content-Type", "application/json")
	createResponse := httptest.NewRecorder()
	router.ServeHTTP(createResponse, create)
	if createResponse.Code != http.StatusCreated || !strings.Contains(createResponse.Body.String(), `"id":7`) {
		t.Fatalf("create response = %d %s", createResponse.Code, createResponse.Body.String())
	}

	listResponse := httptest.NewRecorder()
	router.ServeHTTP(listResponse, httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil))
	if listResponse.Code != http.StatusOK || !strings.Contains(listResponse.Body.String(), `"sessions"`) {
		t.Fatalf("list response = %d %s", listResponse.Code, listResponse.Body.String())
	}

	messagesResponse := httptest.NewRecorder()
	router.ServeHTTP(messagesResponse, httptest.NewRequest(http.MethodGet, "/api/v1/sessions/7/messages", nil))
	if messagesResponse.Code != http.StatusOK || !strings.Contains(messagesResponse.Body.String(), "你好") {
		t.Fatalf("messages response = %d %s", messagesResponse.Code, messagesResponse.Body.String())
	}
}

func TestSessionStreamReturnsMetadataDeltaAndDone(t *testing.T) {
	service := &stubSessionService{prepared: &stubPreparedStream{
		metadata: conversation.StreamMetadata{
			SessionID: 7, UserMessageID: 10, AssistantMessageID: 11, Model: "fake",
		},
		events: []llm.StreamEvent{
			{Type: llm.EventTextDelta, TextDelta: "你好"},
			{Type: llm.EventCompleted, FinishReason: "stop"},
		},
	}}
	router := newSessionTestRouter(t, service)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/sessions/7/stream",
		strings.NewReader(`{"question":"测试"}`),
	)
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK || !response.Flushed {
		t.Fatalf("stream response = %d, flushed=%v", response.Code, response.Flushed)
	}
	assertSSEOrdered(t, response.Body.String(),
		"event: meta",
		`"provider":"fake"`,
		`"model":"fake"`,
		`"session_id":7`,
		`"user_message_id":10`,
		`"assistant_message_id":11`,
		"event: delta",
		`"content":"你好"`,
		"event: done",
		`"message_id":11`,
	)
	if service.question != "测试" || service.sessionID != 7 {
		t.Fatalf("PrepareStream() input = %d %q", service.sessionID, service.question)
	}
	if service.options.UseRAG {
		t.Fatal("ordinary stream unexpectedly enabled RAG")
	}
	if service.userID != 7 {
		t.Fatalf("authenticated user forwarded to service = %d, want 7", service.userID)
	}
}

func TestSessionStreamReturnsRAGSourcesAndValidatedCitations(t *testing.T) {
	service := &stubSessionService{prepared: &stubPreparedStream{
		metadata: conversation.StreamMetadata{
			SessionID: 7, UserMessageID: 10, AssistantMessageID: 11, UseRAG: true, Model: "fake",
		},
		sources:        []grounding.Source{{ID: "KB-1", ChunkID: "chunk-1", Filename: "roadmap.md", Snippet: "Redis cache", Content: "full private content"}},
		citedSourceIDs: []string{"KB-1"},
		events: []llm.StreamEvent{
			{Type: llm.EventTextDelta, TextDelta: "answer [KB-1]"},
			{Type: llm.EventCompleted, FinishReason: "stop"},
		},
	}}
	router := newSessionTestRouter(t, service)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/sessions/7/stream",
		strings.NewReader(`{"question":"Redis?","use_rag":true}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK || !service.options.UseRAG {
		t.Fatalf("RAG response = %d %s, options=%+v", response.Code, response.Body.String(), service.options)
	}
	assertSSEOrdered(t, response.Body.String(),
		"event: meta", `"use_rag":true`,
		"event: sources", `"retrieved_sources"`, `"id":"KB-1"`, `"filename":"roadmap.md"`,
		"event: delta", "answer [KB-1]",
		"event: done", `"cited_source_ids":["KB-1"]`,
	)
	if strings.Contains(response.Body.String(), "full private content") {
		t.Fatal("sources event leaked full source content")
	}
}

func TestSessionStreamReturnsErrorsBeforeSSE(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		prepareErr error
		status     int
		code       string
	}{
		{name: "invalid id", path: "/api/v1/sessions/nope/stream", status: 400, code: "INVALID_SESSION_ID"},
		{name: "not found", path: "/api/v1/sessions/99/stream", prepareErr: conversation.ErrSessionNotFound, status: 404, code: "SESSION_NOT_FOUND"},
		{name: "busy", path: "/api/v1/sessions/7/stream", prepareErr: conversation.ErrSessionBusy, status: 409, code: "SESSION_BUSY"},
		{name: "question too large", path: "/api/v1/sessions/7/stream", prepareErr: conversation.ErrQuestionTooLarge, status: 400, code: "INVALID_REQUEST"},
		{name: "RAG unavailable", path: "/api/v1/sessions/7/stream", prepareErr: conversation.ErrRAGUnavailable, status: 503, code: "RAG_UNAVAILABLE"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &stubSessionService{prepareErr: test.prepareErr}
			router := newSessionTestRouter(t, service)
			request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(`{"question":"test"}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != test.status || !strings.Contains(response.Body.String(), test.code) {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
			if strings.Contains(response.Header().Get("Content-Type"), "text/event-stream") {
				t.Fatalf("error unexpectedly started SSE")
			}
		})
	}
}

func TestTemporaryChatRouteIsNotRegistered(t *testing.T) {
	router := newSessionTestRouter(t, &stubSessionService{})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/chat/stream", strings.NewReader(`{"question":"test"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusNotFound {
		t.Fatalf("temporary route status = %d, want 404", response.Code)
	}
}

func TestSessionStreamEmitsErrorWhenGenerationFails(t *testing.T) {
	service := &stubSessionService{prepared: &stubPreparedStream{
		metadata: conversation.StreamMetadata{SessionID: 1, UserMessageID: 2, AssistantMessageID: 3},
		runErr:   errors.New("generation failed"),
	}}
	router := newSessionTestRouter(t, service)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/1/stream", strings.NewReader(`{"question":"test"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	assertSSEOrdered(t, response.Body.String(), "event: meta", "event: error", `"code":"STREAM_ERROR"`)
	if strings.Contains(response.Body.String(), "event: done") {
		t.Fatalf("failed stream contains done: %s", response.Body.String())
	}
}

type stubSessionService struct {
	created    conversation.Session
	sessions   []conversation.Session
	messages   []conversation.Message
	prepared   conversation.PreparedStream
	prepareErr error
	ownerID    uint64
	userID     uint64
	sessionID  uint64
	question   string
	options    conversation.StreamOptions
}

func (s *stubSessionService) CreateSession(_ context.Context, userID uint64, _ string) (conversation.Session, error) {
	s.userID = userID
	return s.created, nil
}

func (s *stubSessionService) ListSessions(_ context.Context, userID uint64) ([]conversation.Session, error) {
	s.userID = userID
	return s.sessions, nil
}

func (s *stubSessionService) ListMessages(_ context.Context, userID, _ uint64) ([]conversation.Message, error) {
	s.userID = userID
	if s.ownerID != 0 && s.ownerID != userID {
		return nil, conversation.ErrSessionNotFound
	}
	return s.messages, nil
}

func (s *stubSessionService) PrepareStreamWithOptions(
	_ context.Context,
	userID, sessionID uint64,
	question string,
	options conversation.StreamOptions,
) (conversation.PreparedStream, error) {
	s.userID = userID
	s.sessionID = sessionID
	s.question = question
	s.options = options
	if s.prepareErr != nil {
		return nil, s.prepareErr
	}
	if s.prepared == nil {
		s.prepared = &stubPreparedStream{}
	}
	return s.prepared, nil
}

type stubPreparedStream struct {
	metadata       conversation.StreamMetadata
	events         []llm.StreamEvent
	runErr         error
	aborted        bool
	sources        []grounding.Source
	citedSourceIDs []string
}

func (s *stubPreparedStream) Metadata() conversation.StreamMetadata { return s.metadata }
func (s *stubPreparedStream) Sources() []grounding.Source {
	return append([]grounding.Source(nil), s.sources...)
}
func (s *stubPreparedStream) CitedSourceIDs() []string {
	return append([]string(nil), s.citedSourceIDs...)
}
func (s *stubPreparedStream) Run(_ context.Context, emit func(llm.StreamEvent) error) error {
	for _, event := range s.events {
		if err := emit(event); err != nil {
			return err
		}
	}
	return s.runErr
}
func (s *stubPreparedStream) Abort(context.Context) error {
	s.aborted = true
	return nil
}

func newSessionTestRouter(t *testing.T, service SessionService) http.Handler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler, err := NewSessionHandler(service, logger, "fake")
	if err != nil {
		t.Fatalf("NewSessionHandler() error = %v", err)
	}
	router := NewRouter(RouterConfig{ServiceName: "ai_go-test", Logger: logger})
	group := router.Group("/api/v1")
	group.Use(func(c *gin.Context) {
		c.Set(authPrincipalContextKey, auth.Principal{UserID: 7, Username: "alice"})
		c.Next()
	})
	RegisterSessionRoutes(group, handler)
	return router
}

func assertSSEOrdered(t *testing.T, value string, parts ...string) {
	t.Helper()
	position := -1
	for _, part := range parts {
		next := strings.Index(value[position+1:], part)
		if next < 0 {
			t.Fatalf("%q not found after position %d in %q", part, position, value)
		}
		position += next + 1
	}
}
