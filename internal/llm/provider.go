// Package llm defines the model-facing contracts used by the application.
package llm

import "context"

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type Message struct {
	Role    Role
	Content string
}

type ChatRequest struct {
	Messages []Message
}

type EventType string

const (
	EventTextDelta EventType = "text_delta"
	EventCompleted EventType = "completed"
)

type StreamEvent struct {
	Type         EventType
	TextDelta    string
	FinishReason string
}

// Stream exposes one model event at a time. After Next returns false, callers
// must inspect Err and close the stream.
type Stream interface {
	Next() bool
	Event() StreamEvent
	Err() error
	Close() error
}

// Provider starts a model response stream for the supplied messages.
type Provider interface {
	Stream(ctx context.Context, request ChatRequest) (Stream, error)
}
