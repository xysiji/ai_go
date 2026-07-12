// Package fake provides a deterministic model implementation for local tests.
package fake

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ai_go/internal/llm"
)

var ErrSimulated = errors.New("fake provider stream failed")

type Config struct {
	Chunks    []string
	Delay     time.Duration
	FailAfter int
}

func DefaultConfig() Config {
	return Config{
		Chunks: []string{"这是", "一段", "模拟的", "流式回答。"},
		Delay:  150 * time.Millisecond,
	}
}

type Provider struct {
	config Config
}

func New(config Config) (*Provider, error) {
	if len(config.Chunks) == 0 {
		return nil, fmt.Errorf("fake provider requires at least one chunk")
	}
	if config.Delay < 0 {
		return nil, fmt.Errorf("fake provider delay must not be negative")
	}
	if config.FailAfter < 0 || config.FailAfter > len(config.Chunks) {
		return nil, fmt.Errorf("fake provider FailAfter must be between 0 and the chunk count")
	}

	config.Chunks = append([]string(nil), config.Chunks...)
	return &Provider{config: config}, nil
}

func (p *Provider) Stream(ctx context.Context, _ llm.ChatRequest) (llm.Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return &stream{
		ctx:       ctx,
		chunks:    append([]string(nil), p.config.Chunks...),
		delay:     p.config.Delay,
		failAfter: p.config.FailAfter,
	}, nil
}

type stream struct {
	ctx           context.Context
	chunks        []string
	delay         time.Duration
	failAfter     int
	index         int
	completedSent bool
	closed        bool
	currentEvent  llm.StreamEvent
	streamError   error
}

func (s *stream) Next() bool {
	if s.closed || s.streamError != nil || s.completedSent {
		return false
	}

	if err := s.ctx.Err(); err != nil {
		s.streamError = err
		return false
	}

	if s.failAfter > 0 && s.index >= s.failAfter {
		s.streamError = ErrSimulated
		return false
	}

	if s.index < len(s.chunks) {
		if !s.waitForNextChunk() {
			return false
		}

		s.currentEvent = llm.StreamEvent{
			Type:      llm.EventTextDelta,
			TextDelta: s.chunks[s.index],
		}
		s.index++
		return true
	}

	s.currentEvent = llm.StreamEvent{
		Type:         llm.EventCompleted,
		FinishReason: "stop",
	}
	s.completedSent = true
	return true
}

func (s *stream) Event() llm.StreamEvent {
	return s.currentEvent
}

func (s *stream) Err() error {
	return s.streamError
}

func (s *stream) Close() error {
	s.closed = true
	return nil
}

func (s *stream) waitForNextChunk() bool {
	if s.delay == 0 {
		if err := s.ctx.Err(); err != nil {
			s.streamError = err
			return false
		}
		return true
	}

	timer := time.NewTimer(s.delay)
	defer timer.Stop()

	select {
	case <-timer.C:
		return true
	case <-s.ctx.Done():
		s.streamError = s.ctx.Err()
		return false
	}
}
