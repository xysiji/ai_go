package chat

import (
	"context"
	"errors"
	"testing"

	"ai_go/internal/llm"
)

func TestServiceBuildsUserMessageAndEmitsEvents(t *testing.T) {
	providerStream := &stubStream{events: []llm.StreamEvent{
		{Type: llm.EventTextDelta, TextDelta: "你"},
		{Type: llm.EventTextDelta, TextDelta: "好"},
		{Type: llm.EventCompleted, FinishReason: "stop"},
	}}
	provider := &stubProvider{stream: providerStream}
	service := newTestService(t, provider)

	var gotEvents []llm.StreamEvent
	err := service.Stream(context.Background(), "原始问题", func(event llm.StreamEvent) error {
		gotEvents = append(gotEvents, event)
		return nil
	})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}

	if len(provider.request.Messages) != 1 {
		t.Fatalf("message count = %d, want 1", len(provider.request.Messages))
	}
	message := provider.request.Messages[0]
	if message.Role != llm.RoleUser || message.Content != "原始问题" {
		t.Fatalf("message = %#v", message)
	}
	if len(gotEvents) != len(providerStream.events) {
		t.Fatalf("event count = %d, want %d", len(gotEvents), len(providerStream.events))
	}
	if providerStream.closeCount != 1 {
		t.Fatalf("close count = %d, want 1", providerStream.closeCount)
	}
}

func TestServicePropagatesProviderError(t *testing.T) {
	streamErr := errors.New("upstream interrupted")
	providerStream := &stubStream{streamErr: streamErr}
	service := newTestService(t, &stubProvider{stream: providerStream})

	err := service.Stream(context.Background(), "question", func(llm.StreamEvent) error {
		return nil
	})
	if !errors.Is(err, streamErr) {
		t.Fatalf("Stream() error = %v, want wrapped stream error", err)
	}
	if providerStream.closeCount != 1 {
		t.Fatalf("close count = %d, want 1", providerStream.closeCount)
	}
}

func TestServiceStopsWhenEmitterFails(t *testing.T) {
	emitErr := errors.New("client disconnected")
	providerStream := &stubStream{events: []llm.StreamEvent{
		{Type: llm.EventTextDelta, TextDelta: "first"},
		{Type: llm.EventTextDelta, TextDelta: "second"},
		{Type: llm.EventCompleted, FinishReason: "stop"},
	}}
	service := newTestService(t, &stubProvider{stream: providerStream})

	err := service.Stream(context.Background(), "question", func(llm.StreamEvent) error {
		return emitErr
	})
	if !errors.Is(err, emitErr) {
		t.Fatalf("Stream() error = %v, want wrapped emitter error", err)
	}
	if providerStream.index != 1 {
		t.Fatalf("events read = %d, want 1", providerStream.index)
	}
	if providerStream.closeCount != 1 {
		t.Fatalf("close count = %d, want 1", providerStream.closeCount)
	}
}

func TestServiceRejectsIncompleteStream(t *testing.T) {
	providerStream := &stubStream{events: []llm.StreamEvent{
		{Type: llm.EventTextDelta, TextDelta: "partial"},
	}}
	service := newTestService(t, &stubProvider{stream: providerStream})

	err := service.Stream(context.Background(), "question", func(llm.StreamEvent) error {
		return nil
	})
	if !errors.Is(err, ErrIncompleteStream) {
		t.Fatalf("Stream() error = %v, want ErrIncompleteStream", err)
	}
}

func TestServiceValidatesQuestionAndEmitter(t *testing.T) {
	service := newTestService(t, &stubProvider{stream: &stubStream{}})

	if err := service.Stream(context.Background(), "   ", func(llm.StreamEvent) error { return nil }); !errors.Is(err, ErrQuestionRequired) {
		t.Fatalf("empty question error = %v, want ErrQuestionRequired", err)
	}
	if err := service.Stream(context.Background(), "question", nil); !errors.Is(err, ErrEmitterRequired) {
		t.Fatalf("nil emitter error = %v, want ErrEmitterRequired", err)
	}
}

func TestNewServiceRejectsNilProvider(t *testing.T) {
	if _, err := NewService(nil); !errors.Is(err, ErrProviderRequired) {
		t.Fatalf("NewService() error = %v, want ErrProviderRequired", err)
	}
}

type stubProvider struct {
	request   llm.ChatRequest
	stream    llm.Stream
	streamErr error
}

func (p *stubProvider) Stream(_ context.Context, request llm.ChatRequest) (llm.Stream, error) {
	p.request = request
	return p.stream, p.streamErr
}

type stubStream struct {
	events     []llm.StreamEvent
	index      int
	streamErr  error
	closeErr   error
	closeCount int
}

func (s *stubStream) Next() bool {
	if s.index >= len(s.events) {
		return false
	}
	s.index++
	return true
}

func (s *stubStream) Event() llm.StreamEvent {
	return s.events[s.index-1]
}

func (s *stubStream) Err() error {
	return s.streamErr
}

func (s *stubStream) Close() error {
	s.closeCount++
	return s.closeErr
}

func newTestService(t *testing.T, provider llm.Provider) *Service {
	t.Helper()
	service, err := NewService(provider)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service
}
