package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ai_go/internal/chat"
	"ai_go/internal/llm"
	"ai_go/internal/llm/fake"
)

func TestChatStreamReturnsOrderedSSEEvents(t *testing.T) {
	router := newChatTestRouter(t, fake.Config{
		Chunks: []string{"你好\n", "**Go**"},
	})
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/chat/stream",
		strings.NewReader(`{"question":"hello"}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("Content-Type"); got != "text/event-stream; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if !response.Flushed {
		t.Fatal("response was not flushed")
	}

	body := response.Body.String()
	assertOrdered(t, body,
		"event: meta",
		`data: {"provider":"fake"}`,
		"event: delta",
		`data: {"content":"你好\n"}`,
		`data: {"content":"**Go**"}`,
		"event: done",
		`data: {"finish_reason":"stop"}`,
	)
}

func TestChatStreamPreservesUTF8Question(t *testing.T) {
	streamer := &recordingChatStreamer{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler, err := NewChatHandler(streamer, logger, "test")
	if err != nil {
		t.Fatalf("NewChatHandler() error = %v", err)
	}
	router := NewRouter(RouterConfig{ServiceName: "ai_go-test", Logger: logger})
	RegisterChatRoutes(router, handler)

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/chat/stream",
		strings.NewReader(`{"question":"请只回答：你好，世界！"}`),
	)
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if streamer.question != "请只回答：你好，世界！" {
		t.Fatalf("question = %q", streamer.question)
	}
}

func TestChatStreamRejectsInvalidRequestBeforeSSE(t *testing.T) {
	router := newChatTestRouter(t, fake.Config{Chunks: []string{"unused"}})

	tests := []struct {
		name string
		body string
	}{
		{name: "invalid JSON", body: `{"question":`},
		{name: "empty question", body: `{"question":"   "}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/chat/stream", strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
			}
			if !strings.Contains(response.Body.String(), `"code":"INVALID_REQUEST"`) {
				t.Fatalf("body = %q, want unified INVALID_REQUEST", response.Body.String())
			}
			if strings.Contains(response.Header().Get("Content-Type"), "text/event-stream") {
				t.Fatalf("invalid request unexpectedly started SSE")
			}
		})
	}
}

func TestChatStreamSendsErrorWithoutDoneWhenProviderFails(t *testing.T) {
	router := newChatTestRouter(t, fake.Config{
		Chunks:    []string{"first", "second"},
		FailAfter: 1,
	})
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/chat/stream",
		strings.NewReader(`{"question":"trigger failure"}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	body := response.Body.String()
	assertOrdered(t, body, "event: meta", "event: delta", "event: error")
	if strings.Contains(body, "event: done") {
		t.Fatalf("body contains done after error: %q", body)
	}
	if !strings.Contains(body, `"code":"STREAM_ERROR"`) {
		t.Fatalf("body = %q, want STREAM_ERROR", body)
	}
}

func TestChatStreamStopsOnCancelledRequest(t *testing.T) {
	router := newChatTestRouter(t, fake.Config{
		Chunks: []string{"should not be sent"},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/chat/stream",
		strings.NewReader(`{"question":"cancelled"}`),
	).WithContext(ctx)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	body := response.Body.String()
	if !strings.Contains(body, "event: meta") {
		t.Fatalf("body = %q, want meta event", body)
	}
	if strings.Contains(body, "event: delta") || strings.Contains(body, "event: done") || strings.Contains(body, "event: error") {
		t.Fatalf("cancelled stream produced terminal or delta event: %q", body)
	}
}

func TestNewChatHandlerValidatesDependencies(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	provider, err := fake.New(fake.Config{Chunks: []string{"x"}})
	if err != nil {
		t.Fatalf("fake.New() error = %v", err)
	}
	service, err := chat.NewService(provider)
	if err != nil {
		t.Fatalf("chat.NewService() error = %v", err)
	}

	if _, err := NewChatHandler(nil, logger, "fake"); err == nil {
		t.Fatal("NewChatHandler() error = nil for missing service")
	}
	if _, err := NewChatHandler(service, nil, "fake"); err == nil {
		t.Fatal("NewChatHandler() error = nil for missing logger")
	}
	if _, err := NewChatHandler(service, logger, " "); err == nil {
		t.Fatal("NewChatHandler() error = nil for missing provider name")
	}
}

func newChatTestRouter(t *testing.T, fakeConfig fake.Config) http.Handler {
	t.Helper()
	provider, err := fake.New(fakeConfig)
	if err != nil {
		t.Fatalf("fake.New() error = %v", err)
	}
	service, err := chat.NewService(provider)
	if err != nil {
		t.Fatalf("chat.NewService() error = %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler, err := NewChatHandler(service, logger, "fake")
	if err != nil {
		t.Fatalf("NewChatHandler() error = %v", err)
	}
	router := NewRouter(RouterConfig{ServiceName: "ai_go-test", Logger: logger})
	RegisterChatRoutes(router, handler)
	return router
}

func assertOrdered(t *testing.T, value string, parts ...string) {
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

type recordingChatStreamer struct {
	question string
}

func (s *recordingChatStreamer) Stream(
	_ context.Context,
	question string,
	emit func(llm.StreamEvent) error,
) error {
	s.question = question
	return emit(llm.StreamEvent{Type: llm.EventCompleted, FinishReason: "stop"})
}
