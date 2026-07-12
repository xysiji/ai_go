package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ai_go/internal/llm"
)

const testAPIKey = "test-secret"

func TestProviderStreamsEventsAndMapsRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("request path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+testAPIKey {
			t.Errorf("Authorization = %q", got)
		}

		var request chatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		if request.Model != "test-model" || !request.Stream || request.MaxTokens != 64 {
			t.Errorf("unexpected request: %+v", request)
		}
		if request.Thinking == nil || request.Thinking.Type != "disabled" {
			t.Errorf("Thinking = %+v, want disabled", request.Thinking)
		}
		if len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[1].Content != "你好" {
			t.Errorf("unexpected messages: %+v", request.Messages)
		}

		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"你"},"finish_reason":null}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, `data: {"choices":[]}`)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":""},"finish_reason":null}]}`)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"好"},"finish_reason":"stop"}]}`)
		fmt.Fprintln(w, `data: [DONE]`)
	}))
	defer server.Close()

	provider := newTestProvider(t, server.URL+"/v1", server.Client())
	stream, err := provider.Stream(context.Background(), llm.ChatRequest{Messages: []llm.Message{
		{Role: llm.RoleSystem, Content: "简洁回答"},
		{Role: llm.RoleUser, Content: "你好"},
	}})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	defer stream.Close()

	var events []llm.StreamEvent
	for stream.Next() {
		events = append(events, stream.Event())
	}
	if err := stream.Err(); err != nil {
		t.Fatalf("stream error = %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("event count = %d, want 3: %+v", len(events), events)
	}
	if events[0].TextDelta != "你" || events[1].TextDelta != "好" {
		t.Fatalf("delta events = %+v", events[:2])
	}
	if events[2].Type != llm.EventCompleted || events[2].FinishReason != "stop" {
		t.Fatalf("completion event = %+v", events[2])
	}
}

func TestProviderReturnsSanitizedHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(w, `{"error":{"message":"invalid key %s"}}`, testAPIKey)
	}))
	defer server.Close()

	provider := newTestProvider(t, server.URL, server.Client())
	_, err := provider.Stream(context.Background(), testChatRequest())
	if err == nil {
		t.Fatal("Stream() error = nil")
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Fatalf("Stream() error leaked API key: %v", err)
	}
	if !strings.Contains(err.Error(), "HTTP 401") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("Stream() error = %v", err)
	}
}

func TestStreamRejectsMalformedJSON(t *testing.T) {
	server := newStreamServer(t, "data: not-json\n")
	defer server.Close()

	provider := newTestProvider(t, server.URL, server.Client())
	stream, err := provider.Stream(context.Background(), testChatRequest())
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	defer stream.Close()

	if stream.Next() {
		t.Fatal("Next() = true for malformed JSON")
	}
	if stream.Err() == nil || !strings.Contains(stream.Err().Error(), "decode model stream event") {
		t.Fatalf("stream error = %v", stream.Err())
	}
}

func TestStreamDetectsUnexpectedEOF(t *testing.T) {
	server := newStreamServer(t, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n")
	defer server.Close()

	provider := newTestProvider(t, server.URL, server.Client())
	stream, err := provider.Stream(context.Background(), testChatRequest())
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	defer stream.Close()

	if !stream.Next() || stream.Event().TextDelta != "partial" {
		t.Fatalf("first event = %+v, error = %v", stream.Event(), stream.Err())
	}
	if stream.Next() {
		t.Fatal("second Next() = true")
	}
	if !errors.Is(stream.Err(), ErrUnexpectedEOF) {
		t.Fatalf("stream error = %v, want ErrUnexpectedEOF", stream.Err())
	}
}

func TestStreamStopsWhenContextIsCancelled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()

	provider := newTestProvider(t, server.URL, server.Client())
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := provider.Stream(ctx, testChatRequest())
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	cancel()
	defer stream.Close()

	if stream.Next() {
		t.Fatal("Next() = true after cancellation")
	}
	if !errors.Is(stream.Err(), context.Canceled) {
		t.Fatalf("stream error = %v, want context.Canceled", stream.Err())
	}
}

func TestNewRejectsInvalidConfiguration(t *testing.T) {
	_, err := New(Config{})
	if err == nil {
		t.Fatal("New() error = nil")
	}
}

func newTestProvider(t *testing.T, baseURL string, client *http.Client) *Provider {
	t.Helper()
	client.Timeout = 2 * time.Second
	provider, err := New(Config{
		BaseURL:         baseURL,
		APIKey:          testAPIKey,
		Model:           "test-model",
		MaxTokens:       64,
		DisableThinking: true,
		Client:          client,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return provider
}

func testChatRequest() llm.ChatRequest {
	return llm.ChatRequest{Messages: []llm.Message{{Role: llm.RoleUser, Content: "test"}}}
}

func newStreamServer(t *testing.T, response string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, response)
	}))
}
