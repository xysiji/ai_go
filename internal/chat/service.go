// Package chat coordinates model streams for chat use cases.
package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ai_go/internal/llm"
)

var (
	ErrProviderRequired = errors.New("chat provider is required")
	ErrQuestionRequired = errors.New("question is required")
	ErrEmitterRequired  = errors.New("event emitter is required")
	ErrNilStream        = errors.New("provider returned a nil stream")
	ErrIncompleteStream = errors.New("provider stream ended without completion")
)

type Service struct {
	provider llm.Provider
}

func NewService(provider llm.Provider) (*Service, error) {
	if provider == nil {
		return nil, ErrProviderRequired
	}
	return &Service{provider: provider}, nil
}

// Stream sends each provider event to emit in the same order it was received.
func (s *Service) Stream(
	ctx context.Context,
	question string,
	emit func(llm.StreamEvent) error,
) (err error) {
	if strings.TrimSpace(question) == "" {
		return ErrQuestionRequired
	}
	if emit == nil {
		return ErrEmitterRequired
	}

	stream, err := s.provider.Stream(ctx, llm.ChatRequest{
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: question},
		},
	})
	if err != nil {
		return fmt.Errorf("start provider stream: %w", err)
	}
	if stream == nil {
		return ErrNilStream
	}
	defer func() {
		if closeErr := stream.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("close provider stream: %w", closeErr)
		}
	}()

	completed := false
	for stream.Next() {
		event := stream.Event()
		if completed {
			return fmt.Errorf("provider emitted %q after completion", event.Type)
		}

		switch event.Type {
		case llm.EventTextDelta:
		case llm.EventCompleted:
			completed = true
		default:
			return fmt.Errorf("unsupported provider event type %q", event.Type)
		}

		if err := emit(event); err != nil {
			return fmt.Errorf("emit stream event: %w", err)
		}
	}

	if err := stream.Err(); err != nil {
		return fmt.Errorf("read provider stream: %w", err)
	}
	if !completed {
		return ErrIncompleteStream
	}

	return nil
}
